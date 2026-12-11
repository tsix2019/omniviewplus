package probe

import (
	"strings"
	"testing"
)

const jsonDoc = `{
  "status": "ok", "count": 3, "ratio": 0.5, "up": true, "none": null,
  "tags": ["a", "b"], "num_str": "42",
  "data": {"token": "abc", "items": [{"id": 7, "name": "x y"}]}
}`

func TestEvalJSON(t *testing.T) {
	tests := []struct {
		path, expect string
		want         bool
	}{
		{"status", "== ok", true},
		{"status", `== "ok"`, true},
		{"status", "== OK", false},
		{"status", "!= ok", false},
		{"status", "!= down", true},
		{"status", "", true},
		{"status", "exists", true},
		{"status", "> 1", false},
		{"count", "== 3", true},
		{"count", "== 3.0", true},
		{"count", "!= 3", false},
		{"count", "> 2", true},
		{"count", ">= 3", true},
		{"count", "< 3", false},
		{"count", "<= 3", true},
		{"ratio", "< 1", true},
		{"up", "== true", true},
		{"up", "!= false", true},
		{"none", "== null", true},
		{"none", "exists", true},
		{"missing", "exists", false},
		{"missing", "!= x", false},
		{"tags", "contains b", true},
		{"tags", "contains c", false},
		{"tags[1]", "== b", true},
		{"tags[5]", "exists", false},
		{"data.items[0].id", "== 7", true},
		{"data.items[0].name", "== x y", true},
		{"data.items[0].name", "contains x y", true},
		{"data.items[0].name", "contains z", false},
		{"data.items[1].id", "exists", false},
		{"data.token.deeper", "exists", false},
		{"num_str", "> 40", true},
		{"num_str", "== 42", true},
		{"data", "exists", true},
	}
	for _, tt := range tests {
		t.Run(tt.path+" "+tt.expect, func(t *testing.T) {
			err := EvalJSON([]byte(jsonDoc), tt.path, tt.expect)
			if (err == nil) != tt.want {
				t.Fatalf("EvalJSON(%q, %q) error = %v, want pass = %v", tt.path, tt.expect, err, tt.want)
			}
		})
	}
}

func TestEvalJSONRootArray(t *testing.T) {
	if err := EvalJSON([]byte(`[{"a": [[1, 2], [3, 4]]}]`), "[0].a[1][0]", "== 3"); err != nil {
		t.Fatalf("EvalJSON() error = %v", err)
	}
}

func TestEvalJSONErrors(t *testing.T) {
	if err := EvalJSON([]byte("<html>"), "status", "== ok"); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Errorf("non-JSON body: error = %v", err)
	}
	if err := EvalJSON([]byte(jsonDoc), "missing", "== 1"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing path: error = %v", err)
	}
	// The detail names the condition but never quotes the response: probe
	// details reach the hub and every viewer, and the body of a local
	// service is not theirs to read (D7).
	err := EvalJSON([]byte(jsonDoc), "count", "> 5")
	if err == nil || err.Error() != "json condition failed: count > 5 (got a number)" {
		t.Errorf("failed condition: error = %v", err)
	}
	err = EvalJSON([]byte(jsonDoc), "data.token", "== secret")
	if err == nil || strings.Contains(err.Error(), "abc") {
		t.Errorf("failed condition must not quote the value: error = %v", err)
	}
}

func TestValidateJSONCond(t *testing.T) {
	tests := []struct {
		path, expect string
		ok           bool
	}{
		{"", "", true},
		{"a", "", true},
		{"a.b[0].c", "exists", true},
		{"[0].a", ">= 1.5", true},
		{"a", "contains two words", true},
		{"", "== 1", false},
		{"a..b", "", false},
		{".a", "", false},
		{"a.", "", false},
		{"a[x]", "", false},
		{"a[-1]", "", false},
		{"a[0", "", false},
		{"a[0]b", "", false},
		{"a]", "", false},
		{"a.[0]", "", false},
		{"a", "~= 3", false},
		{"a", "> abc", false},
		{"a", "==", false},
		{"a", "contains", false},
		{"a", "is 3", false},
		{"a", "> NaN", false},
		{"a", "> Inf", false},
		{"a", "> 0x10", false},
		{"a", "> +1", false},
		{"a", "> 1e999", false},
		{"a", "> -1.5e3", true},
		{"a[+1]", "", false},
		{"a[ 1]", "", false},
		{"a[1_0]", "", false},
		{"a[99999999999999999999]", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.path+"|"+tt.expect, func(t *testing.T) {
			err := ValidateJSONCond(tt.path, tt.expect)
			if (err == nil) != tt.ok {
				t.Fatalf("ValidateJSONCond(%q, %q) error = %v, want ok = %v", tt.path, tt.expect, err, tt.ok)
			}
		})
	}
}

func TestExtractJSON(t *testing.T) {
	tests := []struct{ path, want string }{
		{"data.token", "abc"},
		{"count", "3"},
		{"ratio", "0.5"},
		{"up", "true"},
		{"none", "null"},
		{"data.items[0]", `{"id":7,"name":"x y"}`},
		{"tags", `["a","b"]`},
	}
	for _, tt := range tests {
		got, err := ExtractJSON([]byte(jsonDoc), tt.path)
		if err != nil || got != tt.want {
			t.Errorf("ExtractJSON(%q) = %q, %v; want %q", tt.path, got, err, tt.want)
		}
	}
	if _, err := ExtractJSON([]byte(jsonDoc), "missing"); err == nil {
		t.Error("ExtractJSON(missing) must fail")
	}
	if _, err := ExtractJSON([]byte("nope"), "a"); err == nil {
		t.Error("ExtractJSON on a non-JSON body must fail")
	}
}

// D14: a failed condition names the JSON type it found, never the value.
func TestEvalJSONNamesTheFoundType(t *testing.T) {
	tests := []struct{ path, expect, want string }{
		{"status", "== down", "json condition failed: status == down (got a string)"},
		{"count", "> 5", "json condition failed: count > 5 (got a number)"},
		{"none", "!= null", "json condition failed: none != null (got null)"},
		{"tags", "contains z", "json condition failed: tags contains z (got an array)"},
		{"data", "== 1", "json condition failed: data == 1 (got an object)"},
		{"up", "== false", "json condition failed: up == false (got a boolean)"},
	}
	for _, tt := range tests {
		if err := EvalJSON([]byte(jsonDoc), tt.path, tt.expect); err == nil || err.Error() != tt.want {
			t.Errorf("EvalJSON(%q, %q) = %v, want %q", tt.path, tt.expect, err, tt.want)
		}
	}
}

// Numeric comparisons accept strings only when they hold a JSON number.
func TestEvalJSONNumericStringsUseJSONSyntax(t *testing.T) {
	doc := []byte(`{"ok":"42","neg":"-1.5e2","nan":"NaN","inf":"Infinity","hex":"0x10","space":" 42","plus":"+1","under":"1_000"}`)
	for path, want := range map[string]bool{
		"ok": true, "neg": false, "nan": false, "inf": false, "hex": false, "space": false, "plus": false, "under": false,
	} {
		if err := EvalJSON(doc, path, "> 0"); (err == nil) != want {
			t.Errorf("EvalJSON(%s > 0) error = %v, want pass = %v", path, err, want)
		}
	}
	if err := EvalJSON(doc, "neg", "< 0"); err != nil {
		t.Errorf("-1.5e2 < 0: %v", err)
	}
}
