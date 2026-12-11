package api

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/probe"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	domainProbeIntervalSec = 43200   // the hub looks a domain up every 12 hours
	maxPushIntervalSec     = 2678400 // 31 days
	maxPushGraceSec        = 604800  // 7 days
	maxProbeTargetLen      = 512     // characters, as in phase 1
	maxProbeExpectLen      = 256
	pushTokenPrefix        = "ovp_hb_"
	minExpectStatus        = 100
	maxExpectStatus        = 599

	// probeSecretMask replaces multistep header values and bodies for
	// callers that may not see them (decision D10). Sent back on update it
	// means "unchanged", like the channel secrets of hub/notify.
	probeSecretMask = "********"
)

// probeAPI serves the probe routes: agent probes of a device and hub probes.
type probeAPI struct {
	s *Server
	d Deps
}

func init() { registrars = append(registrars, registerProbeRoutesP2) }

// registerProbeRoutesP2 replaces three of the phase-1 probe routes and adds
// the hub-probe routes. DELETE /api/v1/probes/{id} and the history route stay
// with their phase-1 handlers in handlers_probes.go.
func registerProbeRoutesP2(s *Server) {
	a := &probeAPI{s: s, d: s.d}
	s.Handle("GET /api/v1/probes", auth.RoleViewer, a.list)
	s.Handle("POST /api/v1/probes", auth.RoleOperator, a.createHub)
	s.Handle("GET /api/v1/devices/{id}/probes", auth.RoleViewer, a.listDevice)
	s.Handle("POST /api/v1/devices/{id}/probes", auth.RoleOperator, a.createDevice)
	s.Handle("PUT /api/v1/probes/{id}", auth.RoleOperator, a.update)
}

// probeJSON is the Probe schema.
type probeJSON struct {
	ID             int64             `json:"id"`
	DeviceID       *int64            `json:"device_id"`
	Runner         string            `json:"runner"`
	Name           string            `json:"name"`
	Kind           string            `json:"kind"`
	Target         string            `json:"target"`
	IntervalSec    int               `json:"interval_sec"`
	TimeoutSec     int               `json:"timeout_sec"`
	Expect         string            `json:"expect"`
	ExpectStatus   int               `json:"expect_status"`
	Severity       string            `json:"severity"`
	Enabled        bool              `json:"enabled"`
	Params         store.ProbeParams `json:"params"`
	LastOK         *bool             `json:"last_ok"`
	LastCheckedAt  int64             `json:"last_checked_at"`
	LastValue      *float64          `json:"last_value"`
	AgentSupported bool              `json:"agent_supported"`
	CreatedAt      int64             `json:"created_at"`
}

// probeCreatedJSON is the ProbeCreated schema.
type probeCreatedJSON struct {
	probeJSON
	PushToken string `json:"push_token,omitempty"`
	PushURL   string `json:"push_url,omitempty"`
}

// probeInput is the ProbeInput schema; pointers tell "absent" from zero.
type probeInput struct {
	Name         string            `json:"name"`
	Kind         string            `json:"kind"`
	Target       string            `json:"target"`
	IntervalSec  *int              `json:"interval_sec"`
	TimeoutSec   *int              `json:"timeout_sec"`
	Expect       string            `json:"expect"`
	ExpectStatus int               `json:"expect_status"`
	Severity     string            `json:"severity"`
	Enabled      *bool             `json:"enabled"`
	Params       store.ProbeParams `json:"params"`
}

func probeBadRequest(format string, args ...any) error {
	return badRequest(fmt.Sprintf(format, args...))
}

// maskProbeSecrets reports whether the caller of r sees multistep header
// values and bodies masked: viewers and read-scope tokens (decision D10).
func maskProbeSecrets(r *http.Request) bool {
	p, ok := auth.FromContext(r.Context())
	return !ok || p.ReadOnly || !p.Role.AtLeast(auth.RoleOperator)
}

// maskedSteps returns a copy of steps with every non-empty header value and
// body replaced by probeSecretMask. The stored probe is not modified.
func maskedSteps(steps []store.ProbeStep) []store.ProbeStep {
	if steps == nil {
		return nil
	}
	out := make([]store.ProbeStep, len(steps))
	for i, st := range steps {
		if st.Headers != nil {
			h := make(map[string]string, len(st.Headers))
			for k, v := range st.Headers {
				if v != "" {
					v = probeSecretMask
				}
				h[k] = v
			}
			st.Headers = h
		}
		if st.Body != "" {
			st.Body = probeSecretMask
		}
		out[i] = st
	}
	return out
}

func toProbeJSON(p *store.Probe, caps []string, mask bool) probeJSON {
	out := probeJSON{
		ID: p.ID, Runner: p.Runner, Name: p.Name, Kind: p.Kind, Target: p.Target,
		IntervalSec: p.IntervalSec, TimeoutSec: p.TimeoutSec, Expect: p.Expect, ExpectStatus: p.ExpectStatus,
		Severity: p.Severity, Enabled: p.Enabled, Params: p.Params,
		LastOK: p.LastOK, LastCheckedAt: p.LastCheckedAt, LastValue: p.LastValue,
		AgentSupported: true, CreatedAt: p.CreatedAt,
	}
	if mask {
		out.Params.Steps = maskedSteps(p.Params.Steps)
	}
	if p.DeviceID != 0 {
		id := p.DeviceID
		out.DeviceID = &id
		out.AgentSupported = ingest.AgentSupports(p, caps)
	}
	return out
}

// capsCache looks device capabilities up once per request.
type capsCache struct {
	st *store.Store
	m  map[int64][]string
}

func (c *capsCache) get(ctx context.Context, deviceID int64) ([]string, error) {
	if deviceID == 0 {
		return nil, nil
	}
	if caps, ok := c.m[deviceID]; ok {
		return caps, nil
	}
	caps, err := c.st.DeviceCapabilities(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	if c.m == nil {
		c.m = map[int64][]string{}
	}
	c.m[deviceID] = caps
	return caps, nil
}

func (a *probeAPI) writeList(w http.ResponseWriter, r *http.Request, probes []store.Probe) error {
	cache := capsCache{st: a.d.Store}
	mask := maskProbeSecrets(r)
	items := make([]probeJSON, 0, len(probes))
	for i := range probes {
		caps, err := cache.get(r.Context(), probes[i].DeviceID)
		if err != nil {
			return err
		}
		items = append(items, toProbeJSON(&probes[i], caps, mask))
	}
	WriteJSON(w, http.StatusOK, newList(items))
	return nil
}

func (a *probeAPI) one(r *http.Request, id int64) (probeJSON, error) {
	ctx := r.Context()
	p, err := a.d.Store.ProbeByID(ctx, id)
	if err != nil {
		return probeJSON{}, err
	}
	cache := capsCache{st: a.d.Store}
	caps, err := cache.get(ctx, p.DeviceID)
	if err != nil {
		return probeJSON{}, err
	}
	return toProbeJSON(p, caps, maskProbeSecrets(r)), nil
}

func (a *probeAPI) list(w http.ResponseWriter, r *http.Request) error {
	runner := r.URL.Query().Get("runner")
	if runner == "" {
		runner = "hub"
	}
	if runner != "hub" && runner != "agent" && runner != "all" {
		return probeBadRequest("runner must be hub, agent or all")
	}
	all, err := a.d.Store.ListProbes(r.Context(), 0)
	if err != nil {
		return err
	}
	probes := all[:0:0]
	for _, p := range all {
		if runner == "all" || p.Runner == runner {
			probes = append(probes, p)
		}
	}
	return a.writeList(w, r, probes)
}

func (a *probeAPI) listDevice(w http.ResponseWriter, r *http.Request) error {
	dev, err := a.s.deviceFromPath(r)
	if err != nil {
		return err
	}
	probes, err := a.d.Store.ListProbes(r.Context(), dev.ID)
	if err != nil {
		return err
	}
	return a.writeList(w, r, probes)
}

func (a *probeAPI) createHub(w http.ResponseWriter, r *http.Request) error {
	return a.create(w, r, 0)
}

func (a *probeAPI) createDevice(w http.ResponseWriter, r *http.Request) error {
	dev, err := a.s.deviceFromPath(r)
	if err != nil {
		return err
	}
	return a.create(w, r, dev.ID)
}

// probeAuditDetail is the audit detail of a probe change. The target of a
// push probe is empty and its heartbeat token never appears.
func probeAuditDetail(p *store.Probe) map[string]any {
	d := map[string]any{"device_id": p.DeviceID, "name": p.Name, "kind": p.Kind, "enabled": p.Enabled}
	if p.Kind != "push" {
		d["target"] = p.Target
	}
	return d
}

func (a *probeAPI) create(w http.ResponseWriter, r *http.Request, deviceID int64) error {
	var in probeInput
	if err := DecodeJSON(r, &in); err != nil {
		return err
	}
	if in.Kind == "" {
		return probeBadRequest("kind is required")
	}
	p, err := buildProbe(&in, deviceID, in.Kind, nil)
	if err != nil {
		return err
	}
	var token, hash, base string
	if p.Kind == "push" {
		// Checked before anything is stored: the URL is shown only once.
		if base, err = a.s.baseURL(r); err != nil {
			return err
		}
		token, hash = ingest.NewToken(pushTokenPrefix)
	}
	p.CreatedAt = a.d.Clock.Now().UnixMilli()
	id, err := a.d.Store.AddProbe(r.Context(), &p, hash)
	if err != nil {
		return err
	}
	a.s.Audit(r, "probe.create", probeTarget(id), probeAuditDetail(&p))
	if deviceID != 0 {
		a.s.ing.PushConfig(deviceID)
	}
	body, err := a.one(r, id)
	if err != nil {
		return err
	}
	if deviceID != 0 {
		WriteJSON(w, http.StatusCreated, body)
		return nil
	}
	out := probeCreatedJSON{probeJSON: body}
	if token != "" {
		out.PushToken = token
		out.PushURL = base + "/api/v1/push/" + token
	}
	WriteJSON(w, http.StatusCreated, out)
	return nil
}

func (a *probeAPI) update(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	old, err := a.d.Store.ProbeByID(r.Context(), id)
	if err != nil {
		return err
	}
	var in probeInput
	if err := DecodeJSON(r, &in); err != nil {
		return err
	}
	if in.Kind != "" && in.Kind != old.Kind {
		return probeBadRequest("the kind of a probe cannot be changed; delete it and create a new one")
	}
	p, err := buildProbe(&in, old.DeviceID, old.Kind, old)
	if err != nil {
		return err
	}
	p.ID = id
	// ReplaceProbe keeps kind, device, runner and the push token hash, and
	// resets the last result, which belonged to the previous definition.
	if err := a.d.Store.ReplaceProbe(r.Context(), &p); err != nil {
		return err
	}
	a.s.Audit(r, "probe.update", probeTarget(id), probeAuditDetail(&p))
	if old.DeviceID != 0 {
		a.s.ing.PushConfig(old.DeviceID)
	}
	body, err := a.one(r, id)
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusOK, body)
	return nil
}

var domainName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

// validExpectStatus reports whether code is 0 (any 2xx/3xx) or an HTTP status.
func validExpectStatus(code int) bool {
	return code == 0 || (code >= minExpectStatus && code <= maxExpectStatus)
}

// buildProbe validates the input and returns the probe to store. deviceID 0
// means a hub probe. old is the stored probe on update (nil on create); its
// multistep header values and bodies replace masked ones. Every error is a 400.
func buildProbe(in *probeInput, deviceID int64, kind string, old *store.Probe) (store.Probe, error) {
	p := store.Probe{
		DeviceID: deviceID, Kind: kind,
		IntervalSec: 60, TimeoutSec: 10,
		ExpectStatus: in.ExpectStatus,
		Severity:     in.Severity, Enabled: true,
	}
	var err error
	if p.Name, err = cleanText("name", in.Name, 1, maxNameLen); err != nil {
		return p, err
	}
	if p.Target, err = cleanText("target", in.Target, 0, maxProbeTargetLen); err != nil {
		return p, err
	}
	if p.Expect, err = cleanText("expect", in.Expect, 0, maxProbeExpectLen); err != nil {
		return p, err
	}
	if in.IntervalSec != nil {
		p.IntervalSec = *in.IntervalSec
	}
	if in.TimeoutSec != nil {
		p.TimeoutSec = *in.TimeoutSec
	}
	if in.Enabled != nil {
		p.Enabled = *in.Enabled
	}
	switch p.Severity {
	case "":
		p.Severity = "warning"
	case "info", "warning", "critical":
	default:
		return p, probeBadRequest("severity must be info, warning or critical")
	}
	// Ranges are checked on the int values: p.Spec() converts to uint32,
	// which would wrap 2^32+60 to 60 and let it pass validate.ProbeSpec.
	switch kind {
	case "domain": // ignored: the hub checks every 12 hours
	case "push":
		if p.IntervalSec < validate.MinProbeIntervalSec || p.IntervalSec > maxPushIntervalSec {
			return p, probeBadRequest("interval_sec of a push probe must be %d-%d", validate.MinProbeIntervalSec, maxPushIntervalSec)
		}
	default:
		if p.IntervalSec < validate.MinProbeIntervalSec || p.IntervalSec > validate.MaxProbeIntervalSec {
			return p, probeBadRequest("interval_sec must be %d-%d", validate.MinProbeIntervalSec, validate.MaxProbeIntervalSec)
		}
	}
	if p.TimeoutSec < validate.MinProbeTimeoutSec || p.TimeoutSec > validate.MaxProbeTimeoutSec {
		return p, probeBadRequest("timeout_sec must be %d-%d", validate.MinProbeTimeoutSec, validate.MaxProbeTimeoutSec)
	}
	if !validExpectStatus(p.ExpectStatus) {
		return p, probeBadRequest("expect_status must be 0 or %d-%d", minExpectStatus, maxExpectStatus)
	}
	// Fields that do not belong to the kind are refused, as in phase 1.
	if p.Expect != "" && kind != "http" && kind != "dns" {
		return p, probeBadRequest("expect applies to http and dns probes only")
	}
	if p.ExpectStatus != 0 && kind != "http" {
		return p, probeBadRequest("expect_status applies to http probes only")
	}

	hub := deviceID == 0
	prm := in.Params
	if prm.MinDays < 0 || prm.MinDays > validate.MaxProbeMinDays {
		return p, probeBadRequest("min_days must be 0-%d", validate.MaxProbeMinDays)
	}
	if prm.Count < 0 || prm.Count > validate.MaxProbeCount {
		return p, probeBadRequest("count must be 0-%d", validate.MaxProbeCount)
	}
	if prm.GraceSec < 0 || prm.GraceSec > maxPushGraceSec {
		return p, probeBadRequest("grace_sec must be 0-%d", maxPushGraceSec)
	}
	for i := range prm.Steps {
		if !validExpectStatus(prm.Steps[i].ExpectStatus) {
			return p, probeBadRequest("step %d: expect_status must be 0 or %d-%d", i+1, minExpectStatus, maxExpectStatus)
		}
	}

	// Keep only the parameters that belong to the kind.
	switch kind {
	case "http":
		p.Params = store.ProbeParams{JSONPath: display.StripBidi(prm.JSONPath), JSONExpect: display.StripBidi(prm.JSONExpect)}
	case "multistep":
		steps, err := cleanSteps(prm.Steps)
		if err != nil {
			return p, err
		}
		if err := unmaskSteps(steps, old); err != nil {
			return p, err
		}
		p.Params = store.ProbeParams{Steps: steps}
	case "tls", "domain":
		p.Params = store.ProbeParams{MinDays: prm.MinDays}
	case "icmp":
		p.Params = store.ProbeParams{Count: prm.Count}
	case "dns":
		p.Params = store.ProbeParams{DNSType: display.StripBidi(prm.DNSType), DNSServer: display.StripBidi(prm.DNSServer)}
	case "push":
		p.Params = store.ProbeParams{GraceSec: prm.GraceSec}
	case "tcp", "process", "container":
	default:
		return p, probeBadRequest("unknown probe kind %q", kind)
	}

	switch kind {
	case "process", "container":
		if hub {
			return p, probeBadRequest("%s probes need an agent: create them on a device", kind)
		}
	case "domain":
		if !hub {
			return p, probeBadRequest("domain probes are run by the hub: create them with POST /api/v1/probes")
		}
		p.Target = strings.ToLower(p.Target)
		if len(p.Target) > 253 || !domainName.MatchString(p.Target) {
			return p, probeBadRequest("target must be a domain name such as example.com")
		}
		p.IntervalSec = domainProbeIntervalSec
		return p, nil
	case "push":
		if !hub {
			return p, probeBadRequest("push probes are judged by the hub: create them with POST /api/v1/probes")
		}
		p.Target, p.TimeoutSec = "", 10
		return p, nil
	}

	// Everything else can be sent to an agent, so the wire validation applies
	// (including validate.StepURL for every multistep step).
	spec := p.Spec()
	if err := validate.ProbeSpec(spec); err != nil {
		return p, probeBadRequest("%s", err.Error())
	}
	applySpec(&p, spec)
	if kind == "http" {
		// Phase 1 refuses credentials in a target URL; step URLs are
		// checked by validate.StepURL.
		if u, err := url.Parse(p.Target); err != nil || u.User != nil {
			return p, probeBadRequest("target must not contain credentials")
		}
	}
	if err := probe.ValidateJSONCond(p.Params.JSONPath, p.Params.JSONExpect); err != nil {
		return p, probeBadRequest("json condition: %s", err.Error())
	}
	for i, st := range p.Params.Steps {
		if err := probe.ValidateJSONCond(st.JSONPath, st.JSONExpect); err != nil {
			return p, probeBadRequest("step %d: json condition: %s", i+1, err.Error())
		}
		for name, path := range st.Extract {
			if err := probe.ValidateJSONCond(path, ""); err != nil {
				return p, probeBadRequest("step %d: extract %q: %s", i+1, name, err.Error())
			}
		}
	}
	return p, nil
}

// cleanSteps returns a copy of steps with the bidi controls removed from
// the method, URL, expectations and extract paths (decision D2). Header
// names containing bidi or control characters are refused rather than
// cleaned, so two names can never collide. Header values and the body are
// secrets sent as given. Control characters elsewhere are left for
// validate.ProbeSpec to refuse or remove.
func cleanSteps(steps []store.ProbeStep) ([]store.ProbeStep, error) {
	if len(steps) == 0 {
		return nil, nil
	}
	out := make([]store.ProbeStep, len(steps))
	for i, st := range steps {
		for k := range st.Headers {
			if display.StripBidi(k) != k || strings.ContainsFunc(k, unicode.IsControl) {
				return nil, probeBadRequest("step %d: header name %q contains control or bidi characters", i+1, k)
			}
		}
		st.Method = display.StripBidi(st.Method)
		st.URL = display.StripBidi(st.URL)
		st.Expect = display.StripBidi(st.Expect)
		st.JSONPath = display.StripBidi(st.JSONPath)
		st.JSONExpect = display.StripBidi(st.JSONExpect)
		st.Headers = maps.Clone(st.Headers)
		if st.Extract != nil {
			// Names are checked against a strict pattern by validate.ProbeSpec.
			ex := make(map[string]string, len(st.Extract))
			for name, path := range st.Extract {
				ex[name] = display.StripBidi(path)
			}
			st.Extract = ex
		}
		out[i] = st
	}
	return out, nil
}

// unmaskSteps replaces header values and bodies sent back as
// probeSecretMask with the values stored for the same step of old. A
// restored value is only accepted while the step's method and full URL are
// unchanged (as notify.MergeMasked requires every destination field to be
// equal), so a hidden secret can never be sent anywhere new. A partly masked
// value, or a mask with nothing stored, is refused.
func unmaskSteps(steps []store.ProbeStep, old *store.Probe) error {
	var stored []store.ProbeStep
	if old != nil {
		stored = old.Params.Steps
	}
	for i := range steps {
		st := &steps[i]
		var prev *store.ProbeStep
		if i < len(stored) {
			prev = &stored[i]
		}
		restore := func(what, v, have string) (string, error) {
			if !strings.Contains(v, probeSecretMask) {
				return v, nil
			}
			if v != probeSecretMask {
				return "", probeBadRequest("step %d: %s is partly masked; enter the real value", i+1, what)
			}
			if prev == nil || have == "" {
				return "", probeBadRequest("step %d: %s was sent masked but nothing is stored; enter the real value", i+1, what)
			}
			if !sameRequest(st, prev) {
				return "", probeBadRequest("step %d: the method or url changed; enter the real value of %s", i+1, what)
			}
			return have, nil
		}
		if len(st.Headers) > 0 {
			h := maps.Clone(st.Headers)
			for k, v := range st.Headers {
				var have string
				if prev != nil {
					have = headerValue(prev.Headers, k)
				}
				nv, err := restore(fmt.Sprintf("header %q", k), v, have)
				if err != nil {
					return err
				}
				h[k] = nv
			}
			st.Headers = h
		}
		var have string
		if prev != nil {
			have = prev.Body
		}
		body, err := restore("the body", st.Body, have)
		if err != nil {
			return err
		}
		st.Body = body
	}
	return nil
}

// headerValue looks a header name up as HTTP does, ignoring case.
func headerValue(h map[string]string, name string) string {
	if v, ok := h[name]; ok {
		return v
	}
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// sameRequest reports whether two steps send the same method to the same
// URL. The scheme and host compare in ASCII lower case (strings.EqualFold
// would match the Kelvin sign with "k"); path, query and fragment compare
// exactly. An empty method is GET, as validate.ProbeSpec defaults it.
func sameRequest(a, b *store.ProbeStep) bool {
	method := func(m string) string {
		if m == "" {
			return "GET"
		}
		return asciiUpper(m)
	}
	if method(a.Method) != method(b.Method) {
		return false
	}
	ua, err1 := url.Parse(a.URL)
	ub, err2 := url.Parse(b.URL)
	if err1 != nil || err2 != nil || ua.Host == "" || ua.User != nil || ub.User != nil {
		return false
	}
	return asciiLower(ua.Scheme) == asciiLower(ub.Scheme) && asciiLower(ua.Host) == asciiLower(ub.Host) &&
		ua.EscapedPath() == ub.EscapedPath() && ua.RawQuery == ub.RawQuery && ua.ForceQuery == ub.ForceQuery &&
		ua.EscapedFragment() == ub.EscapedFragment()
}

func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, s)
}

func asciiUpper(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return r - ('a' - 'A')
		}
		return r
	}, s)
}

// applySpec copies the fields that validate.ProbeSpec normalised back into p.
func applySpec(p *store.Probe, spec *ovpv1.ProbeSpec) {
	p.Target, p.Expect = spec.GetTarget(), spec.GetExpect()
	p.Params.JSONPath, p.Params.JSONExpect = spec.GetJsonPath(), spec.GetJsonExpect()
	p.Params.DNSType, p.Params.DNSServer = spec.GetDnsType(), spec.GetDnsServer()
	p.Params.Steps = nil
	for _, st := range spec.GetSteps() {
		p.Params.Steps = append(p.Params.Steps, store.ProbeStep{
			Method: st.GetMethod(), URL: st.GetUrl(), Headers: st.GetHeaders(), Body: st.GetBody(),
			ExpectStatus: int(st.GetExpectStatus()), Expect: st.GetExpect(),
			JSONPath: st.GetJsonPath(), JSONExpect: st.GetJsonExpect(), Extract: st.GetExtract(),
		})
	}
}
