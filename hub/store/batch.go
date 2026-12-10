package store

import "context"

// batch buffers samples, probe results and last-seen updates between commits.
type batch struct{}

// initBatch prepares the buffers and loads the series cache.
func (s *Store) initBatch(ctx context.Context) error { return nil }

// flush commits buffered rows. Without force it only commits once the size
// or age threshold is reached. It runs on the writer goroutine.
func (s *Store) flush(force bool) error { return nil }
