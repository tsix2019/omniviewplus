// Package dockertest is an in-memory fake of the parts of the Docker Engine
// API used by the agent. It is only imported from tests.
package dockertest

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/dockerapi"
)

// LogFrame is one multiplexed log frame (Stream: 1 stdout, 2 stderr).
type LogFrame struct {
	Stream byte
	Data   string
}

// Container describes one fake container.
type Container struct {
	ID, Name, Image, State string
	Health                 string // "" means no health check
	Created                int64  // Unix seconds
	Ports                  []dockerapi.Port
	RestartCount           int
	TTY                    bool
	ExitCode               int       // State.ExitCode of inspect
	OOMKilled              bool      // State.OOMKilled of inspect
	FinishedAt             time.Time // State.FinishedAt of inspect; zero is reported as Docker's "never"

	CPUTotal                            uint64 // nanoseconds
	MemUsage, MemInactiveFile, MemLimit uint64
	NoNetwork                           bool // host networking: stats carry no "networks"
	Rx, Tx                              uint64

	Logs []LogFrame
}

// Fake serves the fake API over HTTP.
type Fake struct {
	FollowStarted chan string
	FollowEnded   chan string

	mu         sync.Mutex
	containers []*Container
	requests   []string
	live       map[string][]chan LogFrame
	srv        *httptest.Server
}

// New starts a fake daemon holding the given containers.
func New(containers ...*Container) *Fake {
	f := &Fake{
		FollowStarted: make(chan string, 16),
		FollowEnded:   make(chan string, 16),
		containers:    containers,
		live:          map[string][]chan LogFrame{},
	}
	f.srv = httptest.NewServer(f.Handler())
	return f
}

func (f *Fake) Close() { f.srv.Close() }

// Host returns the address in OVP_DOCKER_HOST form.
func (f *Fake) Host() string { return "tcp://" + f.srv.Listener.Addr().String() }

func (f *Fake) Add(c *Container) {
	f.mu.Lock()
	f.containers = append(f.containers, c)
	f.mu.Unlock()
}

// Update mutates one container under the fake's lock.
func (f *Fake) Update(name string, fn func(c *Container)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c := f.find(name); c != nil {
		fn(c)
	}
}

// Push delivers a frame to every in-flight follow request of the container.
func (f *Fake) Push(name string, fr LogFrame) {
	f.mu.Lock()
	chans := append([]chan LogFrame(nil), f.live[name]...)
	f.mu.Unlock()
	for _, ch := range chans {
		ch <- fr
	}
}

// Requests counts received requests whose path starts with prefix.
func (f *Fake) Requests(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.requests {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

// find must be called with f.mu held.
func (f *Fake) find(idOrName string) *Container {
	for _, c := range f.containers {
		if c.ID == idOrName || c.Name == idOrName {
			return c
		}
	}
	return nil
}

func (f *Fake) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_ping", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("OK")) })
	mux.HandleFunc("GET /containers/json", f.list)
	mux.HandleFunc("GET /containers/{id}/json", f.inspect)
	mux.HandleFunc("GET /containers/{id}/stats", f.stats)
	mux.HandleFunc("GET /containers/{id}/logs", f.logs)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, r.URL.Path)
		f.mu.Unlock()
		mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func notFound(w http.ResponseWriter, id string) {
	writeJSON(w, http.StatusNotFound, map[string]string{"message": "No such container: " + id})
}

func truthy(v string) bool { return v == "1" || v == "true" }

func (f *Fake) list(w http.ResponseWriter, r *http.Request) {
	all := truthy(r.URL.Query().Get("all"))
	f.mu.Lock()
	out := []map[string]any{}
	for _, c := range f.containers {
		if !all && c.State != "running" {
			continue
		}
		ports := []map[string]any{}
		for _, p := range c.Ports {
			m := map[string]any{"PrivatePort": p.PrivatePort, "Type": p.Type}
			if p.PublicPort != 0 {
				m["IP"], m["PublicPort"] = p.IP, p.PublicPort
			}
			ports = append(ports, m)
		}
		out = append(out, map[string]any{
			"Id": c.ID, "Names": []string{"/" + c.Name}, "Image": c.Image, "ImageID": "sha256:0000",
			"Command": "/entrypoint.sh", "Created": c.Created, "State": c.State, "Status": "Up 2 hours",
			"Ports": ports, "Labels": map[string]string{},
		})
	}
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func (f *Fake) inspect(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	f.mu.Lock()
	c := f.find(id)
	if c == nil {
		f.mu.Unlock()
		notFound(w, id)
		return
	}
	state := map[string]any{"Status": c.State, "Running": c.State == "running", "ExitCode": c.ExitCode, "OOMKilled": c.OOMKilled, "FinishedAt": finishedAt(c.FinishedAt)}
	if c.Health != "" {
		state["Health"] = map[string]any{"Status": c.Health, "FailingStreak": 0}
	}
	out := map[string]any{
		"Id": c.ID, "Name": "/" + c.Name, "Created": "2026-09-10T12:26:40.000000000Z",
		"RestartCount": c.RestartCount, "State": state,
		"Config": map[string]any{"Tty": c.TTY, "Image": c.Image},
	}
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func (f *Fake) stats(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("stream") != "false" || q.Get("one-shot") != "true" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "fake requires stream=false&one-shot=true"})
		return
	}
	id := r.PathValue("id")
	f.mu.Lock()
	c := f.find(id)
	if c == nil {
		f.mu.Unlock()
		notFound(w, id)
		return
	}
	out := map[string]any{
		"read":         "2026-09-22T03:33:20.000000000Z",
		"cpu_stats":    map[string]any{"cpu_usage": map[string]any{"total_usage": c.CPUTotal}, "system_cpu_usage": int64(739306590000000), "online_cpus": 4},
		"precpu_stats": map[string]any{"cpu_usage": map[string]any{"total_usage": 0}},
		"memory_stats": map[string]any{"usage": c.MemUsage, "limit": c.MemLimit, "stats": map[string]any{"inactive_file": c.MemInactiveFile, "active_file": 4096}},
	}
	if !c.NoNetwork {
		out["networks"] = map[string]any{"eth0": map[string]any{"rx_bytes": c.Rx, "tx_bytes": c.Tx, "rx_packets": 10, "tx_packets": 10}}
	}
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func (f *Fake) logs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q := r.URL.Query()
	f.mu.Lock()
	c := f.find(id)
	if c == nil {
		f.mu.Unlock()
		notFound(w, id)
		return
	}
	name, tty := c.Name, c.TTY
	frames := append([]LogFrame(nil), c.Logs...)
	var ch chan LogFrame
	follow := truthy(q.Get("follow"))
	if follow {
		ch = make(chan LogFrame, 64)
		f.live[name] = append(f.live[name], ch)
	}
	f.mu.Unlock()

	if n, err := strconv.Atoi(q.Get("tail")); err == nil && n < len(frames) {
		frames = frames[len(frames)-n:]
	}
	if tty {
		w.Header().Set("Content-Type", "application/vnd.docker.raw-stream")
	} else {
		w.Header().Set("Content-Type", "application/vnd.docker.multiplexed-stream")
	}
	w.WriteHeader(http.StatusOK)
	write := func(fr LogFrame) {
		if !tty {
			hdr := [8]byte{fr.Stream}
			binary.BigEndian.PutUint32(hdr[4:], uint32(len(fr.Data)))
			w.Write(hdr[:])
		}
		w.Write([]byte(fr.Data))
	}
	for _, fr := range frames {
		write(fr)
	}
	http.NewResponseController(w).Flush()
	if !follow {
		return
	}
	f.FollowStarted <- name
	for {
		select {
		case fr := <-ch:
			write(fr)
			http.NewResponseController(w).Flush()
		case <-r.Context().Done():
			f.FollowEnded <- name
			return
		}
	}
}

func finishedAt(t time.Time) string {
	if t.IsZero() {
		return "0001-01-01T00:00:00Z"
	}
	return t.UTC().Format(time.RFC3339Nano)
}
