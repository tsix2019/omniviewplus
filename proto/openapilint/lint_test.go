// Package openapilint validates proto/openapi.yaml. CI runs it as the
// "OpenAPI lint" job.
package openapilint

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func load(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile(filepath.Join("..", "openapi.yaml"))
	if err != nil {
		t.Fatalf("load proto/openapi.yaml: %v", err)
	}
	return doc
}

func TestDocumentIsValidOpenAPI(t *testing.T) {
	if err := load(t).Validate(context.Background()); err != nil {
		t.Fatalf("proto/openapi.yaml is not valid: %v", err)
	}
}

func TestUpdateRoutesAreDescribed(t *testing.T) {
	doc := load(t)
	for _, path := range []string{"/api/v1/system/update-check", "/api/v1/devices/{id}/upgrade"} {
		item := doc.Paths.Find(path)
		if item == nil || item.Post == nil {
			t.Errorf("POST %s is missing from proto/openapi.yaml", path)
		}
	}
}
