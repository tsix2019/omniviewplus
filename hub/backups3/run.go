package backups3

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// Settings keys that record the outcome of the last run for the status endpoint.
const (
	KeyLastUploadAt = "backup.s3.last_upload_at" // Unix milliseconds of the last successful upload
	KeyLastObject   = "backup.s3.last_object"    // object key of the last successful upload
	KeyLastError    = "backup.s3.last_error"     // last failure text; "" after a success
)

// Recorder is where Run reports outcomes. *store.Store implements it.
type Recorder interface {
	SetSettings(ctx context.Context, kv map[string]string) error
	InsertSystemAudit(ctx context.Context, atMS int64, action, target string, detail any) error
}

const maxErrorLen = 500

// recordTimeout bounds the writes that record an outcome. They use a context
// detached from the run's, so a run cut short by its deadline or by shutdown
// is still recorded (the store is closed only after the background tasks).
const recordTimeout = 30 * time.Second

// errText is the text of a failure as it is logged, audited and shown by the
// status route: one line, no control or bidi characters, the credentials and
// the endpoint replaced by "***", at most maxErrorLen characters. Errors of
// this package are already in that form; this is applied once more to
// anything else.
func (c *Client) errText(err error) string {
	s := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(err.Error())
	s = display.Clean(s, len(s)+1)
	return display.Clean(c.scrub.Replace(s), maxErrorLen)
}

// Run uploads one finished local backup and then prunes old objects, never
// the one just uploaded. It has no error result on purpose: a failure is
// logged, audited and recorded for the status endpoint, and never reaches the
// code that made the local backup.
func (c *Client) Run(ctx context.Context, filePath, name string, rec Recorder, clk clock.Clock, log *slog.Logger) {
	record := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	}
	report := func(action, lastError, text string) {
		log.Error("s3 backup step failed", "action", action, "object", c.ObjectKey(name), "err", text)
		rctx, cancel := record()
		defer cancel()
		if aerr := rec.InsertSystemAudit(rctx, clk.Now().UnixMilli(), action, name, map[string]any{
			"object": c.ObjectKey(name),
			"error":  text,
		}); aerr != nil {
			log.Error("s3 backup: writing the audit row failed", "err", aerr)
		}
		if serr := rec.SetSettings(rctx, map[string]string{KeyLastError: lastError}); serr != nil {
			log.Error("s3 backup: recording the failure failed", "err", serr)
		}
	}

	if err := c.Upload(ctx, filePath, name); err != nil {
		text := c.errText(err)
		report("backup.s3_upload_fail", text, text)
		return
	}
	log.Info("s3 backup uploaded", "object", c.ObjectKey(name))
	rctx, cancel := record()
	err := rec.SetSettings(rctx, map[string]string{
		KeyLastUploadAt: strconv.FormatInt(clk.Now().UnixMilli(), 10),
		KeyLastObject:   c.ObjectKey(name),
		KeyLastError:    "",
	})
	cancel()
	if err != nil {
		log.Error("s3 backup: recording the upload failed", "err", err)
	}

	removed, err := c.Prune(ctx, name)
	if len(removed) > 0 {
		log.Info("s3 backups pruned", "removed", removed)
	}
	if err != nil {
		text := c.errText(err)
		report("backup.s3_prune_fail", display.Clean("prune: "+text, maxErrorLen), text)
	}
}

// runTimeout bounds one upload and the prune after it. A variable so that
// tests can lower it.
var runTimeout = 2 * time.Hour

// Uploader runs Client.Run in one background goroutine, so uploads never
// overlap: two backups close together would otherwise upload and prune
// concurrently. A backup that is still waiting when a newer one arrives is
// skipped; the newer one carries the same data and more.
type Uploader struct {
	c   *Client
	rec Recorder
	clk clock.Clock
	log *slog.Logger

	mu      sync.Mutex
	pending *job
	wake    chan struct{}
}

type job struct{ path, name string }

// NewUploader returns an Uploader; start its Run as a background task.
func NewUploader(c *Client, rec Recorder, clk clock.Clock, log *slog.Logger) *Uploader {
	return &Uploader{c: c, rec: rec, clk: clk, log: log, wake: make(chan struct{}, 1)}
}

// Enqueue hands a finished local backup to the worker. It never blocks.
func (u *Uploader) Enqueue(path, name string) {
	u.mu.Lock()
	if u.pending != nil {
		u.log.Warn("s3 backup: a newer backup replaces one that was still waiting for upload",
			"skipped", u.pending.name, "queued", name)
	}
	u.pending = &job{path: path, name: name}
	u.mu.Unlock()
	select {
	case u.wake <- struct{}{}:
	default: // the worker is already signalled
	}
}

// Run uploads queued backups one at a time until ctx ends. Each run is
// bounded by runTimeout; ending ctx (shutdown) cancels the running upload,
// which is then recorded as failed, and Run returns. A backup still queued
// at shutdown is dropped with a log line; it stays on the local disk.
func (u *Uploader) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			u.dropPending()
			return
		case <-u.wake:
		}
		u.mu.Lock()
		j := u.pending
		u.pending = nil
		u.mu.Unlock()
		if j == nil {
			continue
		}
		if ctx.Err() != nil { // shutdown began while this job was queued
			u.logDropped(j)
			return
		}
		jctx, cancel := context.WithTimeout(ctx, runTimeout)
		u.c.Run(jctx, j.path, j.name, u.rec, u.clk, u.log)
		cancel()
	}
}

// dropPending drops the queued backup, if any, at shutdown.
func (u *Uploader) dropPending() {
	u.mu.Lock()
	j := u.pending
	u.pending = nil
	u.mu.Unlock()
	if j != nil {
		u.logDropped(j)
	}
}

func (u *Uploader) logDropped(j *job) {
	u.log.Warn("s3 backup: shutting down; the queued upload was dropped (the local backup is kept)", "name", j.name)
}
