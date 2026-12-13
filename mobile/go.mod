// This stub marks mobile/ as a separate Go module, so that `go test ./...`,
// `go vet ./...` and `go list ./...` from the repository root stop here and
// never build the Go code that some npm packages ship in mobile/node_modules.
// The app itself has no Go code.
module mobile-js-ignore

go 1.26.0
