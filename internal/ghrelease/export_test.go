package ghrelease

import "testing"

// SetMaxAssetBodyForTesting lowers the asset size limit for the duration of a
// test.
func SetMaxAssetBodyForTesting(tb testing.TB, n int64) {
	old := maxAssetBody
	maxAssetBody = n
	tb.Cleanup(func() { maxAssetBody = old })
}

// SetExtractLimitsForTesting lowers the Extract bounds (total uncompressed
// bytes, bytes per file, number of entries) for the duration of a test.
func SetExtractLimitsForTesting(tb testing.TB, total, file int64, entries int) {
	oldTotal, oldFile, oldEntries := maxExtractTotal, maxExtractFile, maxExtractEntries
	maxExtractTotal, maxExtractFile, maxExtractEntries = total, file, entries
	tb.Cleanup(func() { maxExtractTotal, maxExtractFile, maxExtractEntries = oldTotal, oldFile, oldEntries })
}
