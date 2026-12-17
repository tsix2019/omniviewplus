package alert

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// maxTestErrorBytes bounds the reason returned by a test send.
const maxTestErrorBytes = 300

// minTestInterval is the shortest time between two test sends of a channel.
const minTestInterval = 10 * time.Second

// testGate throttles the test sends of one channel: mu is held while a test
// is in flight (taken with TryLock, never waited on) and guards last, the
// engine-clock time the previous test started.
type testGate struct {
	mu   sync.Mutex
	last time.Time
}

func rateLimited(msg string) error {
	return api.Error(http.StatusTooManyRequests, "rate_limited", msg)
}

// startTest claims the channel's test slot. It fails with 429 while another
// test of the channel is in flight or within minTestInterval of the previous
// one. On success the caller must call the returned release.
func (e *Engine) startTest(channelID int64) (release func(), err error) {
	v, _ := e.testGates.LoadOrStore(channelID, &testGate{})
	g := v.(*testGate)
	if !g.mu.TryLock() {
		return nil, rateLimited("a test of this channel is already running")
	}
	now := e.clk.Now()
	if !g.last.IsZero() && now.Sub(g.last) < minTestInterval {
		g.mu.Unlock()
		return nil, rateLimited("wait 10 seconds between tests of a channel")
	}
	g.last = now
	return g.mu.Unlock, nil
}

type channelJSON struct {
	ID          int64           `json:"id"`
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Config      json.RawMessage `json:"config"` // always masked
	Enabled     bool            `json:"enabled"`
	MinSeverity string          `json:"min_severity"`
	DigestSec   int             `json:"digest_sec"`
	CreatedAt   int64           `json:"created_at"`
}

type channelInput struct {
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Config      json.RawMessage `json:"config"`
	Enabled     *bool           `json:"enabled"`
	MinSeverity string          `json:"min_severity"`
	DigestSec   *int            `json:"digest_sec"` // nil keeps the stored value (0 for a new channel)
}

type channelTestJSON struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

// toChannelJSON decrypts the stored config only to mask it; a config that
// cannot be decrypted is shown as an empty object.
func (e *Engine) toChannelJSON(c *store.Channel) channelJSON {
	cfg, _ := e.disp.OpenConfig(c.ConfigEnc)
	return channelJSON{
		ID: c.ID, Name: c.Name, Type: c.Type, Config: notify.MaskConfig(cfg),
		Enabled: c.Enabled, MinSeverity: c.MinSeverity, DigestSec: c.DigestSec, CreatedAt: c.CreatedAt,
	}
}

// containsMask reports whether any string in a decoded JSON value contains the mask.
func containsMask(v any) bool {
	switch v := v.(type) {
	case string:
		return strings.Contains(v, notify.Mask)
	case []any:
		for _, x := range v {
			if containsMask(x) {
				return true
			}
		}
	case map[string]any:
		for _, x := range v {
			if containsMask(x) {
				return true
			}
		}
	}
	return false
}

// buildChannel validates the input and returns the channel to store, with the
// config sealed. old is the channel being replaced, nil when creating. admin
// says whether the caller is an administrator: only an administrator may set
// or change the relay of an app channel (see checkAppRelay).
//
// The stored config is exactly what MergeMasked produced and the type's
// Validate accepted: masked values resolved against the stored config, then
// checked strictly (canonical keys only), never the raw submission.
func (e *Engine) buildChannel(in *channelInput, old *store.Channel, admin bool) (store.Channel, error) {
	c := store.Channel{Name: cleanName(in.Name), Type: in.Type, Enabled: true, MinSeverity: in.MinSeverity}
	if in.Enabled != nil {
		c.Enabled = *in.Enabled
	}
	if c.MinSeverity == "" {
		c.MinSeverity = "info"
	}
	if c.Name == "" || len(c.Name) > 64 {
		return c, badRequest("name must be 1-64 bytes")
	}
	// An unknown min_severity would let every alert through.
	if !notify.ValidSeverity(c.MinSeverity) {
		return c, badRequest("min_severity must be info, warning or critical")
	}
	// digest_sec: omitted keeps the stored value (0 for a new channel), so a
	// client that does not know the field cannot turn a digest off. Checked
	// here so a bad value is a 400, never the database CHECK.
	if old != nil {
		c.DigestSec = old.DigestSec
	}
	if in.DigestSec != nil {
		if !notify.ValidDigestSec(*in.DigestSec) {
			return c, badRequest("digest_sec must be 0, 60, 300, 900 or 1800")
		}
		c.DigestSec = *in.DigestSec
	}

	var oldCfg json.RawMessage
	if old != nil {
		if c.Type == "" {
			c.Type = old.Type
		}
		if c.Type != old.Type {
			return c, badRequest("the type of a channel cannot be changed; create a new channel instead")
		}
		// If the stored config cannot be decrypted, masked values cannot be
		// resolved and MergeMasked asks for the real ones.
		oldCfg, _ = e.disp.OpenConfig(old.ConfigEnc)
	}
	impl, ok := e.disp.Channel(c.Type)
	if !ok {
		return c, badRequest("type must be one of %s", strings.Join(e.disp.Types(), ", "))
	}
	if len(in.Config) == 0 {
		return c, badRequest("config is required")
	}
	if old == nil {
		// Nothing is stored yet, so a masked value can never mean "unchanged".
		var v any
		if json.Unmarshal(in.Config, &v) == nil && containsMask(v) {
			return c, badRequest("config: masked values cannot be used when creating a channel; enter the real values")
		}
	}
	cfg, err := notify.MergeMasked(in.Config, oldCfg)
	if err != nil {
		return c, badRequest("config: %v", err)
	}
	if c.Type == notify.AppType && !admin {
		if err := checkAppRelay(cfg, old, oldCfg); err != nil {
			return c, err
		}
	}
	if err := impl.Validate(cfg); errors.Is(err, notify.ErrNoPushRelay) {
		// The panel recognises this one by its text, so it keeps no prefix.
		return c, badRequest("%v", err)
	} else if err != nil {
		return c, badRequest("config: %v", err)
	}
	if c.ConfigEnc, err = e.disp.SealConfig(cfg); err != nil {
		return c, err
	}
	return c, nil
}

// checkAppRelay refuses an app channel config from a non-administrator whose
// relay differs from the one stored on the channel ("" for a new channel).
// An operator could otherwise point the channel at a server of their own and
// collect the push tokens of every user's phones (P4-d). Sending the stored
// relay back unchanged, as the panel does when an operator edits other
// fields, is allowed.
func checkAppRelay(cfg json.RawMessage, old *store.Channel, oldCfg json.RawMessage) error {
	stored := ""
	if old != nil && old.Type == notify.AppType {
		stored = notify.AppRelay(oldCfg)
	}
	if notify.AppRelay(cfg) != stored {
		return api.Error(http.StatusForbidden, "forbidden", "only an administrator can set or change the relay of an app channel")
	}
	return nil
}

// isAdmin reports whether the request was made by an administrator.
func isAdmin(r *http.Request) bool {
	p, ok := auth.FromContext(r.Context())
	return ok && p != nil && p.Role.AtLeast(auth.RoleAdmin)
}

func nameTaken() error {
	return api.Error(http.StatusConflict, "conflict", "a channel with this name already exists")
}

// boundTestError limits the reason of a failed test send to maxTestErrorBytes
// of valid UTF-8, so a chatty server or transport cannot bloat the response.
func boundTestError(s string) string {
	s = strings.ToValidUTF8(s, string(utf8.RuneError))
	if s == "" {
		return "send failed"
	}
	if len(s) <= maxTestErrorBytes {
		return s
	}
	cut := maxTestErrorBytes - len("...")
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

func (e *Engine) listChannels(w http.ResponseWriter, r *http.Request) error {
	channels, err := e.st.ListChannels(r.Context())
	if err != nil {
		return err
	}
	out := listJSON[channelJSON]{Items: make([]channelJSON, 0, len(channels))}
	for i := range channels {
		out.Items = append(out.Items, e.toChannelJSON(&channels[i]))
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (e *Engine) createChannel(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var in channelInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		c, err := e.buildChannel(&in, nil, isAdmin(r))
		if err != nil {
			return err
		}
		c.CreatedAt = e.clk.Now().UnixMilli()
		id, err := e.st.CreateChannel(r.Context(), &c)
		if errors.Is(err, store.ErrChannelNameTaken) {
			return nameTaken()
		} else if err != nil {
			return err
		}
		c.ID = id
		s.Audit(r, "channel.create", strconv.FormatInt(id, 10), map[string]any{"name": c.Name, "type": c.Type, "digest_sec": c.DigestSec})
		api.WriteJSON(w, http.StatusCreated, e.toChannelJSON(&c))
		return nil
	}
}

func (e *Engine) updateChannel(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		var in channelInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		old, err := e.st.GetChannel(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return notFound("channel")
		} else if err != nil {
			return err
		}
		c, err := e.buildChannel(&in, old, isAdmin(r))
		if err != nil {
			return err
		}
		c.ID, c.CreatedAt = id, old.CreatedAt
		switch err := e.st.UpdateChannel(r.Context(), &c); {
		case errors.Is(err, store.ErrChannelNameTaken):
			return nameTaken()
		case errors.Is(err, store.ErrNotFound):
			return notFound("channel")
		case err != nil:
			return err
		}
		s.Audit(r, "channel.update", strconv.FormatInt(id, 10), map[string]any{"name": c.Name, "type": c.Type, "digest_sec": c.DigestSec})
		api.WriteJSON(w, http.StatusOK, e.toChannelJSON(&c))
		return nil
	}
}

func (e *Engine) deleteChannel(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		old, err := e.st.GetChannel(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return notFound("channel")
		} else if err != nil {
			return err
		}
		if err := e.st.DeleteChannel(r.Context(), id); errors.Is(err, store.ErrNotFound) {
			return notFound("channel")
		} else if err != nil {
			return err
		}
		e.testGates.Delete(id)
		// The channel's open digest and other waiting messages fail now
		// (P6-q), so none reaches a new channel that SQLite gives this id.
		e.disp.Forget(id)
		s.Audit(r, "channel.delete", strconv.FormatInt(id, 10), map[string]any{"name": old.Name, "type": old.Type})
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

// testChannel sends one test message and reports the outcome in the body: a
// channel that rejects the message is a result, not an API error. The channel
// packages scrub URLs and credentials from their errors; the reason is also
// bounded here and never written to the audit log. Tests are throttled per
// channel (see startTest); a throttled request sends nothing.
func (e *Engine) testChannel(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		c, err := e.st.GetChannel(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return notFound("channel")
		} else if err != nil {
			return err
		}
		release, err := e.startTest(id)
		if err != nil {
			return err
		}
		defer release()
		out := channelTestJSON{OK: true}
		if err := e.disp.Test(r.Context(), id); err != nil {
			out = channelTestJSON{Error: boundTestError(err.Error())}
		}
		s.Audit(r, "channel.test", strconv.FormatInt(id, 10), map[string]any{"name": c.Name, "ok": out.OK})
		api.WriteJSON(w, http.StatusOK, out)
		return nil
	}
}
