package ghrelease

import "testing"

// SetMaxAssetBodyForTesting lowers the asset size limit for the duration of a
// test.
func SetMaxAssetBodyForTesting(tb testing.TB, n int64) {
	old := maxAssetBody
	maxAssetBody = n
	tb.Cleanup(func() { maxAssetBody = old })
}
