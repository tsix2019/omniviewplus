package clients

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const (
	settingMaskMAC = "clients.mask_mac"

	// maskKeyPurpose names the HMAC key of masked client keys among the
	// keys derived from the hub's master key (secret.Box.DeriveKey). It is
	// not stored anywhere, so a copy of the database or a backup alone
	// cannot turn masked keys back into MACs (preflight B9), and every
	// request derives the same key (preflight C8).
	maskKeyPurpose = "ovp/clients-mask/v1"

	listWindow     = 24 * time.Hour
	activeWindow   = 3 * time.Minute
	defaultSpan    = 24 * time.Hour
	maxHistorySpan = 400 * 24 * time.Hour
	maxListItems   = 256 // most clients one list response holds, busiest first
	maxTextLen     = 64  // hostname and IP, as display.Clean caps them

	// auditEvery is how often looking at the same view of the same device
	// is audited again for the same user: the panel polls the list, and an
	// entry per poll would flood the audit log.
	auditEvery = 15 * time.Minute
	// maxAuditMemory bounds the remembered views; older ones are dropped
	// first when it is reached.
	maxAuditMemory = 4096
)

// Options configures the service.
type Options struct {
	Store     *store.Store
	Secret    *secret.Box // derives the HMAC key of masked client keys
	Clock     clock.Clock
	Retention time.Duration // retention.clients, shown read-only in the settings
}

// Service serves per-client router traffic.
type Service struct {
	o   Options
	srv *api.Server

	mu   sync.Mutex
	seen map[viewKey]int64 // when a view was last audited (Unix ms)
}

// viewKey is who looked at what: the same user through another credential
// kind (session or API token) or from another address is audited apart, so
// a stolen token's reads do not hide behind the user's own panel polling.
type viewKey struct {
	user, device int64
	viaToken     bool
	ip, action   string
}

// New returns the service. o.Secret is required: masked client keys are
// derived from it.
func New(o Options) *Service {
	if o.Secret == nil {
		panic("clients: New needs Options.Secret")
	}
	return &Service{o: o, seen: map[viewKey]int64{}}
}

// RegisterRoutes adds the routes. Every route needs at least operator: the
// data identifies devices on the user's LAN (phase 5 spec, section 6).
func (s *Service) RegisterRoutes(srv *api.Server) {
	s.srv = srv
	srv.Handle("GET /api/v1/devices/{id}/clients", auth.RoleOperator, s.list)
	srv.Handle("GET /api/v1/devices/{id}/clients/history", auth.RoleOperator, s.history)
	srv.Handle("GET /api/v1/system/clients", auth.RoleAdmin, s.getSettings)
	srv.Handle("PUT /api/v1/system/clients", auth.RoleAdmin, s.putSettings)
}

type clientJSON struct {
	Key      string   `json:"key"`
	MAC      string   `json:"mac"`
	IP       string   `json:"ip"`
	Hostname string   `json:"hostname"`
	RxBPS    *float64 `json:"rx_bps"`
	TxBPS    *float64 `json:"tx_bps"`
	RxTotal  float64  `json:"rx_total"`
	TxTotal  float64  `json:"tx_total"`
	LastSeen int64    `json:"last_seen"`
	Active   bool     `json:"active"`
}

type listJSON struct {
	MaskMAC   bool         `json:"mask_mac"`
	UpdatedAt int64        `json:"updated_at"`
	Items     []clientJSON `json:"items"`
}

type pointJSON struct {
	TS  int64   `json:"ts"`
	Avg float64 `json:"avg"`
	Max float64 `json:"max"`
}

type historyJSON struct {
	Key  string      `json:"key"`
	From int64       `json:"from"`
	To   int64       `json:"to"`
	Rx   []pointJSON `json:"rx"`
	Tx   []pointJSON `json:"tx"`
}

type settingsJSON struct {
	MaskMAC        bool  `json:"mask_mac"`
	RetentionHours int64 `json:"retention_hours"`
}

func badRequest(msg string) error { return api.Error(http.StatusBadRequest, "bad_request", msg) }

// refuseReadOnly refuses read-scope API tokens, whatever their user's role
// (controller decision P5-p, like journal logs under D3 and probe secrets
// under D10): such tokens are handed to integrations such as MCP clients,
// which must never get per-client data.
func refuseReadOnly(r *http.Request) error {
	if p, ok := auth.FromContext(r.Context()); ok && p.ReadOnly {
		return api.Error(http.StatusForbidden, "read_only_token", "per-client data needs a session or an API token with the write scope")
	}
	return nil
}

// errDeviceNotFound is the same answer hub/api gives for an unknown device.
func errDeviceNotFound() error { return api.Error(http.StatusNotFound, "not_found", "not found") }

// device parses {id} with api.ParseID and makes sure the device exists; a
// malformed id is a 404 like a missing device (preflight B4). A read-scope
// token is refused first, before anything about the device is revealed.
func (s *Service) device(r *http.Request) (int64, error) {
	if err := refuseReadOnly(r); err != nil {
		return 0, err
	}
	id, ok := api.ParseID(r.PathValue("id"))
	if !ok {
		return 0, errDeviceNotFound()
	}
	if _, err := s.o.Store.GetDevice(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return 0, errDeviceNotFound()
		}
		return 0, err
	}
	return id, nil
}

func (s *Service) masked(ctx context.Context) (bool, error) {
	v, ok, err := s.o.Store.GetSetting(ctx, settingMaskMAC)
	return ok && v == "1", err
}

func (s *Service) maskKey() []byte { return s.o.Secret.DeriveKey(maskKeyPurpose) }

// auditView writes the audit entry action for the caller looking at
// per-client data of device id, at most once per auditEvery for the same
// user, credential kind, client address, device and action. A view counts
// as audited only once the entry is written. The entry never names a client.
func (s *Service) auditView(r *http.Request, action string, id int64) {
	p, ok := auth.FromContext(r.Context())
	if !ok {
		return
	}
	now := s.o.Clock.Now().UnixMilli()
	k := viewKey{user: p.UserID, device: id, viaToken: p.ViaToken, ip: api.ClientIP(r), action: action}
	s.mu.Lock()
	last, ok := s.seen[k]
	s.mu.Unlock()
	if ok && now-last < auditEvery.Milliseconds() {
		return
	}
	if s.srv.AuditErr(r, action, "device:"+strconv.FormatInt(id, 10), nil) != nil {
		return // logged by hub/api; the next view tries again
	}
	s.mu.Lock()
	if len(s.seen) >= maxAuditMemory {
		for old, at := range s.seen {
			if now-at >= auditEvery.Milliseconds() {
				delete(s.seen, old)
			}
		}
		if len(s.seen) >= maxAuditMemory {
			clear(s.seen) // all recent: forgetting them only means extra entries
		}
	}
	s.seen[k] = now
	s.mu.Unlock()
}

// cleanIP keeps an address from the lease file only if it is one.
func cleanIP(s string) string {
	a, err := netip.ParseAddr(s)
	if err != nil {
		return ""
	}
	return display.Clean(a.String(), maxTextLen)
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := s.device(r)
	if err != nil {
		return err
	}
	masked, err := s.masked(ctx)
	if err != nil {
		return err
	}
	now := s.o.Clock.Now().UnixMilli()
	byMAC := map[string]*clientJSON{}
	for _, l := range s.o.Store.ClientLatest(id) {
		if !canonicalMAC(l.Label) || now-l.TS > listWindow.Milliseconds() {
			continue
		}
		c := byMAC[l.Label]
		if c == nil {
			c = &clientJSON{MAC: l.Label}
			byMAC[l.Label] = c
		}
		c.LastSeen = max(c.LastSeen, l.TS)
		fresh := now-l.TS <= activeWindow.Milliseconds()
		v := l.Value
		switch l.Metric {
		case metrics.ClientRxTotal:
			c.RxTotal = v
		case metrics.ClientTxTotal:
			c.TxTotal = v
		case metrics.ClientRxBPS:
			if fresh {
				c.RxBPS = &v
			}
		case metrics.ClientTxBPS:
			if fresh {
				c.TxBPS = &v
			}
		}
	}
	if data, _, err := s.o.Store.ClientSnapshot(ctx, id); err == nil {
		var snap struct {
			Clients []struct {
				MAC      string `json:"mac"`
				IP       string `json:"ip"`
				Hostname string `json:"hostname"`
			} `json:"clients"`
		}
		if json.Unmarshal(data, &snap) == nil {
			for _, e := range snap.Clients {
				if c := byMAC[strings.ToLower(e.MAC)]; c != nil {
					c.IP, c.Hostname = cleanIP(e.IP), display.Clean(e.Hostname, maxTextLen)
				}
			}
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}

	var key []byte
	if masked {
		key = s.maskKey()
	}
	out := listJSON{MaskMAC: masked, Items: make([]clientJSON, 0, len(byMAC))}
	for mac, c := range byMAC {
		c.Active = c.RxBPS != nil || c.TxBPS != nil
		out.UpdatedAt = max(out.UpdatedAt, c.LastSeen)
		if masked {
			c.Key, c.MAC = maskedKey(key, id, mac), maskMAC(mac)
		} else {
			c.Key = mac
		}
		out.Items = append(out.Items, *c)
	}
	rate := func(c clientJSON) float64 {
		var v float64
		if c.RxBPS != nil {
			v += *c.RxBPS
		}
		if c.TxBPS != nil {
			v += *c.TxBPS
		}
		return v
	}
	sort.Slice(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if a.Active != b.Active {
			return a.Active
		}
		if ra, rb := rate(a), rate(b); ra != rb {
			return ra > rb
		}
		if ta, tb := a.RxTotal+a.TxTotal, b.RxTotal+b.TxTotal; ta != tb {
			return ta > tb
		}
		return a.Key < b.Key
	})
	if len(out.Items) > maxListItems {
		out.Items = out.Items[:maxListItems]
	}
	s.auditView(r, "clients.view", id)
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) history(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := s.device(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	key := q.Get("key")
	if key == "" {
		return badRequest("key is required")
	}
	from, to, err := timeRange(q.Get("from"), q.Get("to"), s.o.Clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	label, ok, err := s.resolve(ctx, id, key)
	if err != nil {
		return err
	}
	if !ok {
		return api.Error(http.StatusNotFound, "not_found", "no such client on this device")
	}
	data, err := s.o.Store.ClientRange(ctx, id, label, from, to)
	if err != nil {
		return err
	}
	out := historyJSON{Key: key, From: from, To: to, Rx: []pointJSON{}, Tx: []pointJSON{}}
	for _, sd := range data {
		pts := make([]pointJSON, 0, len(sd.Points))
		for _, p := range sd.Points {
			pts = append(pts, pointJSON{TS: p.TS, Avg: p.Avg, Max: p.Max})
		}
		switch sd.Metric {
		case metrics.ClientRxBPS:
			out.Rx = pts
		case metrics.ClientTxBPS:
			out.Tx = pts
		}
	}
	s.auditView(r, "clients.history", id)
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

// resolve maps a key from the list back to the MAC label. While masking is
// on only masked keys resolve, so a guessed MAC gives nothing; while it is
// off only MACs do.
func (s *Service) resolve(ctx context.Context, id int64, key string) (string, bool, error) {
	masked, err := s.masked(ctx)
	if err != nil {
		return "", false, err
	}
	var mk []byte
	if masked {
		mk = s.maskKey()
	}
	// ClientLatest is sorted by label: each label's entries are adjacent,
	// so one comparison (and one HMAC) per label is enough.
	prev := ""
	for _, l := range s.o.Store.ClientLatest(id) {
		if l.Label == prev || !canonicalMAC(l.Label) {
			continue
		}
		prev = l.Label
		if (masked && maskedKey(mk, id, l.Label) == key) || (!masked && l.Label == key) {
			return l.Label, true, nil
		}
	}
	return "", false, nil
}

// timeRange reads from and to (Unix ms) like the generic metric endpoints:
// to defaults to now, from to 24 hours before to; from must be earlier than
// to and not negative, and the range is at most 400 days.
func timeRange(fromS, toS string, nowMS int64) (int64, int64, error) {
	to := nowMS
	if toS != "" {
		v, err := strconv.ParseInt(toS, 10, 64)
		if err != nil {
			return 0, 0, badRequest("to must be a Unix timestamp in milliseconds")
		}
		to = v
	}
	from := to - defaultSpan.Milliseconds()
	if fromS != "" {
		v, err := strconv.ParseInt(fromS, 10, 64)
		if err != nil {
			return 0, 0, badRequest("from must be a Unix timestamp in milliseconds")
		}
		from = v
	}
	if from < 0 || from >= to {
		return 0, 0, badRequest("from must be earlier than to")
	}
	if to-from > maxHistorySpan.Milliseconds() {
		return 0, 0, badRequest("time range too long; at most 400 days")
	}
	return from, to, nil
}

func (s *Service) getSettings(w http.ResponseWriter, r *http.Request) error {
	masked, err := s.masked(r.Context())
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, settingsJSON{MaskMAC: masked, RetentionHours: int64(s.o.Retention / time.Hour)})
	return nil
}

func (s *Service) putSettings(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		MaskMAC *bool `json:"mask_mac"`
	}
	if err := api.DecodeJSON(r, &req); err != nil {
		return err
	}
	if req.MaskMAC == nil {
		return badRequest("mask_mac is required")
	}
	v := "0"
	if *req.MaskMAC {
		v = "1"
	}
	if err := s.o.Store.SetSetting(r.Context(), settingMaskMAC, v); err != nil {
		return err
	}
	s.srv.Audit(r, "clients.settings", "system", map[string]any{"mask_mac": *req.MaskMAC})
	return s.getSettings(w, r)
}
