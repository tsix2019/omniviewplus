package maintenance

import (
	"context"
	"path/filepath"
	"sync/atomic"
)

// OffsiteFunc copies a finished local backup somewhere else (S3). It reports
// its own failures; nothing it does can affect the local backup.
type OffsiteFunc func(ctx context.Context, info BackupInfo, path string)

var offsite atomic.Pointer[OffsiteFunc]

// offsiteSpawn starts the hook; tests replace it to run inline.
var offsiteSpawn = func(f func()) { go f() }

// SetOffsite registers the function called after every successful Backup.
// Pass nil to disable. Call it during start-up, before backups run.
func SetOffsite(fn OffsiteFunc) {
	if fn == nil {
		offsite.Store(nil)
		return
	}
	offsite.Store(&fn)
}

// runOffsite hands a finished backup to the registered hook without blocking
// the caller. The hook gets a context that is not cancelled when the caller's
// request ends, because an upload can outlive the HTTP request that asked for
// the backup.
func runOffsite(ctx context.Context, info BackupInfo, dir string) {
	fn := offsite.Load()
	if fn == nil {
		return
	}
	detached := context.WithoutCancel(ctx)
	path := filepath.Join(dir, info.Name)
	offsiteSpawn(func() { (*fn)(detached, info, path) })
}
