package traffic

import "context"

// Flush lets the black-box tests (package traffic_test) write the reports
// Observe queued without running RunRecorder.
func (l *Ledger) Flush(ctx context.Context) error { return l.flush(ctx) }
