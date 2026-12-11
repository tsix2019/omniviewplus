// Package e2e holds end-to-end tests that build and start real ovp-hub and
// ovp-agent processes. They are behind the "e2e" build tag:
//
//	go test -tags e2e -count=1 -timeout 20m ./internal/e2e/
//
// Use -short to skip the tests that need more than a minute.
package e2e
