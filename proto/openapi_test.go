package proto_test

import (
	"context"
	"regexp"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/tsix2019/omniviewplus/proto/meta"
)

func loadSpec(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("openapi.yaml")
	if err != nil {
		t.Fatalf("load openapi.yaml: %v", err)
	}
	return doc
}

func TestOpenAPIIsValid(t *testing.T) {
	doc := loadSpec(t)
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("openapi.yaml is not a valid OpenAPI document: %v", err)
	}
}

func TestOpenAPIInfo(t *testing.T) {
	doc := loadSpec(t)
	if doc.Info.Contact == nil || doc.Info.Contact.Email != meta.ContactEmail {
		t.Errorf("info.contact.email = %+v; want %s", doc.Info.Contact, meta.ContactEmail)
	}
	if doc.Info.Contact != nil && doc.Info.Contact.URL != meta.RepoURL {
		t.Errorf("info.contact.url = %q; want %s", doc.Info.Contact.URL, meta.RepoURL)
	}
	if doc.Info.License == nil || doc.Info.License.Name != meta.License {
		t.Errorf("info.license = %+v; want %s", doc.Info.License, meta.License)
	}
	for _, name := range []string{"cookieAuth", "bearerAuth"} {
		if doc.Components.SecuritySchemes[name] == nil {
			t.Errorf("security scheme %s is missing", name)
		}
	}
	for _, name := range []string{"Error", "User", "Device", "Probe"} {
		if doc.Components.Schemas[name] == nil {
			t.Errorf("schema %s is missing", name)
		}
	}
}

// Every operation follows the conventions the hub's contract tests and the
// web client generator rely on. Plans that append paths must keep to them.
func TestOpenAPIOperationConventions(t *testing.T) {
	doc := loadSpec(t)
	snake := regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	ids := map[string]string{}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			where := method + " " + path
			if op.OperationID == "" {
				t.Errorf("%s: operationId is missing", where)
			} else if prev, dup := ids[op.OperationID]; dup {
				t.Errorf("%s: operationId %q is also used by %s", where, op.OperationID, prev)
			}
			ids[op.OperationID] = where
			if op.Responses == nil || op.Responses.Default() == nil {
				t.Errorf("%s: the default (error) response is missing", where)
			}
			public := op.Security != nil && len(*op.Security) == 0
			role, _ := op.Extensions["x-min-role"].(string)
			switch {
			case public && role != "":
				t.Errorf("%s: public operation must not carry x-min-role", where)
			case !public && role != "viewer" && role != "operator" && role != "admin":
				t.Errorf("%s: x-min-role = %q; want viewer, operator or admin (or security: [] for a public operation)", where, role)
			}
		}
	}
	for name, ref := range doc.Components.Schemas {
		for prop := range ref.Value.Properties {
			if !snake.MatchString(prop) {
				t.Errorf("schema %s: property %q is not snake_case", name, prop)
			}
		}
	}
}
