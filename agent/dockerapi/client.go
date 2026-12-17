// Package dockerapi is a minimal Docker Engine API client built on net/http.
// It talks to the daemon over a Unix socket (or TCP) and implements only the
// read-only calls the agent needs. Podman's compatibility API works too.
package dockerapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound is returned when the daemon answers 404.
var ErrNotFound = errors.New("dockerapi: no such container")

// ErrTooLarge is returned when a JSON response exceeds the size bound.
var ErrTooLarge = errors.New("dockerapi: response too large")

// ErrBadName is returned for container names that cannot be used in a path.
var ErrBadName = errors.New("dockerapi: invalid container name")

// checkName refuses names that would change the meaning of the request path.
func checkName(name string) error {
	if name == "" || name == "." || name == ".." {
		return ErrBadName
	}
	return nil
}

const (
	// callTimeout bounds one non-streaming API call.
	callTimeout = 10 * time.Second
	// maxJSONBody bounds every JSON response the daemon can send us.
	maxJSONBody = 8 << 20
	// maxErrBody bounds the error message read from a non-200 response.
	maxErrBody = 64 << 10
)

// refuseRedirect makes the client return 3xx answers as they are: the daemon
// never redirects, so anything that does is treated as an error.
func refuseRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func newTransport(dial func(ctx context.Context, network, addr string) (net.Conn, error)) *http.Transport {
	return &http.Transport{
		DialContext:           dial,
		MaxIdleConns:          4,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: callTimeout, // streaming bodies are bounded by the caller's context
		DisableCompression:    true,
	}
}

type Client struct {
	hc     *http.Client
	base   string
	socket string
}

// New accepts unix:///path, tcp://host:port and http://host:port.
func New(host string) (*Client, error) {
	switch {
	case strings.HasPrefix(host, "unix://"):
		path := strings.TrimPrefix(host, "unix://")
		if path == "" {
			return nil, errors.New("dockerapi: empty unix socket path")
		}
		tr := newTransport(func(ctx context.Context, _, _ string) (net.Conn, error) {
			d := net.Dialer{Timeout: callTimeout}
			return d.DialContext(ctx, "unix", path)
		})
		return &Client{hc: &http.Client{Transport: tr, CheckRedirect: refuseRedirect}, base: "http://docker", socket: path}, nil
	case strings.HasPrefix(host, "tcp://"):
		return newTCP("http://" + strings.TrimRight(strings.TrimPrefix(host, "tcp://"), "/")), nil
	case strings.HasPrefix(host, "http://"):
		return newTCP(strings.TrimRight(host, "/")), nil
	default:
		return nil, fmt.Errorf("dockerapi: unsupported host %q", host)
	}
}

func newTCP(base string) *Client {
	d := net.Dialer{Timeout: callTimeout}
	tr := newTransport(d.DialContext)
	return &Client{hc: &http.Client{Transport: tr, CheckRedirect: refuseRedirect}, base: base}
}

// SocketPath returns the Unix socket path, or "" for TCP hosts.
func (c *Client) SocketPath() string { return c.socket }

// get performs a GET and returns the response only for status 200.
func (c *Client) get(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	defer resp.Body.Close()
	var e struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, maxErrBody)).Decode(&e)
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	return nil, fmt.Errorf("dockerapi: GET %s: %d %s", path, resp.StatusCode, e.Message)
}

func (c *Client) getJSON(ctx context.Context, path string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	resp, err := c.get(ctx, path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONBody+1))
	if err != nil {
		return err
	}
	if len(b) > maxJSONBody {
		return fmt.Errorf("%w: GET %s exceeds %d bytes", ErrTooLarge, path, maxJSONBody)
	}
	return json.Unmarshal(b, v)
}

func (c *Client) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	resp, err := c.get(ctx, "/_ping")
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// Port mirrors the Port object of the container list.
type Port struct {
	IP          string `json:"IP"`
	PrivatePort int    `json:"PrivatePort"`
	PublicPort  int    `json:"PublicPort"`
	Type        string `json:"Type"`
}

// Summary mirrors one entry of GET /containers/json.
type Summary struct {
	ID      string   `json:"Id"`
	Names   []string `json:"Names"`
	Image   string   `json:"Image"`
	State   string   `json:"State"`
	Created int64    `json:"Created"` // Unix seconds
	Ports   []Port   `json:"Ports"`
}

// List returns all containers, including stopped ones.
func (c *Client) List(ctx context.Context) ([]Summary, error) {
	var out []Summary
	err := c.getJSON(ctx, "/containers/json?all=1", &out)
	return out, err
}

// Inspect mirrors the fields used from GET /containers/{id}/json.
type Inspect struct {
	RestartCount int `json:"RestartCount"`
	State        struct {
		Status    string `json:"Status"`
		ExitCode  int    `json:"ExitCode"`  // of the last run; 0 while the first run has not ended
		OOMKilled bool   `json:"OOMKilled"` // the last run was killed for running out of memory
		// FinishedAt is when the last run ended, RFC 3339 with nanoseconds;
		// Docker writes "0001-01-01T00:00:00Z" for a container that never ran.
		FinishedAt string `json:"FinishedAt"`
		Health     *struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
	Config struct {
		Tty bool `json:"Tty"`
	} `json:"Config"`
}

// FinishedTime parses State.FinishedAt. The zero time is returned for a
// missing, unparsable or "never" value.
func (i *Inspect) FinishedTime() time.Time {
	t, err := time.Parse(time.RFC3339Nano, i.State.FinishedAt)
	if err != nil || t.Year() <= 1 {
		return time.Time{}
	}
	return t
}

func (c *Client) Inspect(ctx context.Context, idOrName string) (*Inspect, error) {
	if err := checkName(idOrName); err != nil {
		return nil, err
	}
	var out Inspect
	if err := c.getJSON(ctx, "/containers/"+url.PathEscape(idOrName)+"/json", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Stats mirrors the fields used from a one-shot stats response.
type Stats struct {
	CPU struct {
		Usage struct {
			Total uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
	} `json:"cpu_stats"`
	Memory struct {
		Usage uint64             `json:"usage"`
		Limit uint64             `json:"limit"`
		Stats map[string]float64 `json:"stats"`
	} `json:"memory_stats"`
	Networks map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	} `json:"networks"`
}

// CPUTotal is the cumulative CPU time in nanoseconds.
func (s *Stats) CPUTotal() uint64 { return s.CPU.Usage.Total }

// MemUsed is usage minus inactive file cache, like `docker stats`.
func (s *Stats) MemUsed() uint64 {
	used := s.Memory.Usage
	for _, key := range []string{"total_inactive_file", "inactive_file"} { // cgroup v1, then v2
		if v, ok := s.Memory.Stats[key]; ok {
			if uint64(v) < used {
				used -= uint64(v)
			}
			break
		}
	}
	return used
}

func (s *Stats) MemLimit() uint64 { return s.Memory.Limit }

// NetTotals sums all interfaces. ok is false for host-network containers.
func (s *Stats) NetTotals() (rx, tx uint64, ok bool) {
	for _, n := range s.Networks {
		rx += n.RxBytes
		tx += n.TxBytes
		ok = true
	}
	return rx, tx, ok
}

// Stats takes a single stats sample without waiting for a second cycle.
func (c *Client) Stats(ctx context.Context, id string) (*Stats, error) {
	if err := checkName(id); err != nil {
		return nil, err
	}
	var out Stats
	if err := c.getJSON(ctx, "/containers/"+url.PathEscape(id)+"/stats?stream=false&one-shot=true", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Logs opens the container's log stream and returns plain log bytes: for
// non-TTY containers the 8-byte frame headers are removed and stdout/stderr
// are merged in arrival order. Cancel ctx or Close to stop.
func (c *Client) Logs(ctx context.Context, name string, tail uint32, follow bool) (io.ReadCloser, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	ins, err := c.Inspect(ctx, name)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("stdout", "1")
	q.Set("stderr", "1")
	q.Set("tail", strconv.FormatUint(uint64(tail), 10))
	if follow {
		q.Set("follow", "1")
	} else {
		q.Set("follow", "0")
	}
	resp, err := c.get(ctx, "/containers/"+url.PathEscape(name)+"/logs?"+q.Encode())
	if err != nil {
		return nil, err
	}
	if ins.Config.Tty {
		return resp.Body, nil
	}
	return &demuxBody{demuxReader: demuxReader{br: bufio.NewReaderSize(resp.Body, 64<<10)}, body: resp.Body}, nil
}
