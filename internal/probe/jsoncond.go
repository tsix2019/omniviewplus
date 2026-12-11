package probe

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

// pathSeg is one step of a JSON path: an object key or an array index.
type pathSeg struct {
	key   string
	index int
	isIdx bool
}

// jsonNumberRe is the JSON number syntax (RFC 8259 section 6).
var jsonNumberRe = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?$`)

// parseJSONNumber parses s when it is a finite number in JSON syntax: no
// NaN, Inf, hex, leading "+", underscores or surrounding spaces.
func parseJSONNumber(s string) (float64, bool) {
	if !jsonNumberRe.MatchString(s) {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil && !math.IsInf(f, 0)
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// parsePath parses the dotted-path subset "a.b[0].c".
func parsePath(path string) ([]pathSeg, error) {
	if path == "" {
		return nil, errors.New("empty json path")
	}
	bad := func() ([]pathSeg, error) { return nil, fmt.Errorf("invalid json path %q", path) }
	var segs []pathSeg
	for i := 0; i < len(path); {
		switch path[i] {
		case '.':
			if i == 0 || i+1 >= len(path) || path[i+1] == '.' || path[i+1] == '[' {
				return bad()
			}
			i++
		case '[':
			end := strings.IndexByte(path[i:], ']')
			if end < 0 {
				return bad()
			}
			digits := path[i+1 : i+end]
			if !isDigits(digits) {
				return bad()
			}
			n, err := strconv.Atoi(digits)
			if err != nil {
				return bad()
			}
			segs = append(segs, pathSeg{index: n, isIdx: true})
			i += end + 1
			if i < len(path) && path[i] != '.' && path[i] != '[' {
				return bad()
			}
		case ']':
			return bad()
		default:
			j := i
			for j < len(path) && path[j] != '.' && path[j] != '[' && path[j] != ']' {
				j++
			}
			if j < len(path) && path[j] == ']' {
				return bad()
			}
			segs = append(segs, pathSeg{key: path[i:j]})
			i = j
		}
	}
	return segs, nil
}

func lookupPath(doc any, segs []pathSeg) (any, bool) {
	cur := doc
	for _, s := range segs {
		if s.isIdx {
			arr, ok := cur.([]any)
			if !ok || s.index >= len(arr) {
				return nil, false
			}
			cur = arr[s.index]
			continue
		}
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		v, ok := obj[s.key]
		if !ok {
			return nil, false
		}
		cur = v
	}
	return cur, true
}

// expectCond is a parsed json_expect condition.
type expectCond struct {
	op  string // exists | == | != | > | >= | < | <= | contains
	arg string
}

func (c expectCond) String() string {
	if c.arg == "" {
		return c.op
	}
	return c.op + " " + c.arg
}

// parseExpect parses "== v", "!= v", "> n", ">= n", "< n", "<= n",
// "contains text" and "exists". An empty string means "exists".
func parseExpect(s string) (expectCond, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "exists" {
		return expectCond{op: "exists"}, nil
	}
	// Two-character operators first so that ">=" is not read as ">".
	for _, op := range []string{"==", "!=", ">=", "<=", ">", "<"} {
		if !strings.HasPrefix(s, op) {
			continue
		}
		arg := strings.TrimSpace(s[len(op):])
		if arg == "" {
			return expectCond{}, fmt.Errorf("invalid json_expect %q: missing value", s)
		}
		if op != "==" && op != "!=" {
			if _, ok := parseJSONNumber(arg); !ok {
				return expectCond{}, fmt.Errorf("invalid json_expect %q: %s needs a number", s, op)
			}
		}
		return expectCond{op: op, arg: arg}, nil
	}
	if rest, ok := strings.CutPrefix(s, "contains "); ok {
		if arg := strings.TrimSpace(rest); arg != "" {
			return expectCond{op: "contains", arg: arg}, nil
		}
	}
	return expectCond{}, fmt.Errorf("invalid json_expect %q", s)
}

func (c expectCond) eval(val any, found bool) bool {
	if c.op == "exists" {
		return found
	}
	if !found {
		return false
	}
	switch c.op {
	case "==":
		return jsonEqual(val, c.arg)
	case "!=":
		return !jsonEqual(val, c.arg)
	case "contains":
		return jsonContains(val, c.arg)
	}
	want, _ := parseJSONNumber(c.arg)
	got, ok := jsonNumber(val)
	if !ok {
		return false
	}
	switch c.op {
	case ">":
		return got > want
	case ">=":
		return got >= want
	case "<":
		return got < want
	default: // "<="
		return got <= want
	}
}

// jsonNumber accepts JSON numbers and strings that hold a number in JSON
// syntax.
func jsonNumber(v any) (float64, bool) {
	switch t := v.(type) {
	case json.Number:
		return parseJSONNumber(t.String())
	case string:
		return parseJSONNumber(t)
	}
	return 0, false
}

// jsonType names the JSON type of a decoded value for failure details,
// which never carry the value itself (D14).
func jsonType(v any) string {
	switch v.(type) {
	case string:
		return "a string"
	case json.Number:
		return "a number"
	case bool:
		return "a boolean"
	case nil:
		return "null"
	case []any:
		return "an array"
	case map[string]any:
		return "an object"
	}
	return "a value"
}

// jsonString renders a decoded JSON value as text: strings as they are,
// scalars in their JSON spelling, objects and arrays as compact JSON.
func jsonString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		return strconv.FormatBool(t)
	case nil:
		return "null"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// jsonEqual compares val with arg. arg is read as a JSON literal; when it is
// not one (for example a bare word), the comparison is done on strings.
func jsonEqual(val any, arg string) bool {
	dec := json.NewDecoder(strings.NewReader(arg))
	dec.UseNumber()
	var lit any
	if err := dec.Decode(&lit); err != nil || dec.More() {
		return jsonString(val) == arg
	}
	if n, ok := lit.(json.Number); ok {
		want, err := n.Float64()
		got, isNum := jsonNumber(val)
		return err == nil && isNum && got == want
	}
	return reflect.DeepEqual(val, lit)
}

func jsonContains(val any, arg string) bool {
	switch t := val.(type) {
	case string:
		return strings.Contains(t, arg)
	case []any:
		for _, e := range t {
			if jsonString(e) == arg {
				return true
			}
		}
	}
	return false
}

func decodeJSON(body []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, errors.New("response is not valid JSON")
	}
	return doc, nil
}

// ValidateJSONCond checks the syntax of a json_path / json_expect pair. Both
// empty is valid (no JSON condition); an expectation without a path is not.
func ValidateJSONCond(path, expect string) error {
	if path == "" {
		if strings.TrimSpace(expect) != "" {
			return errors.New("json_expect needs json_path")
		}
		return nil
	}
	if _, err := parsePath(path); err != nil {
		return err
	}
	_, err := parseExpect(expect)
	return err
}

// EvalJSON evaluates the condition against a JSON response body. It returns
// nil when the condition holds and an error describing why it does not. The
// error names the path, the condition and the JSON type found, but never
// quotes the response.
func EvalJSON(body []byte, path, expect string) error {
	if _, err := parsePath(path); err != nil {
		return err
	}
	if _, err := parseExpect(expect); err != nil {
		return err
	}
	doc, err := decodeJSON(body)
	if err != nil {
		return err
	}
	return evalDoc(doc, path, expect)
}

// evalDoc is EvalJSON on a decoded document.
func evalDoc(doc any, path, expect string) error {
	segs, err := parsePath(path)
	if err != nil {
		return err
	}
	cond, err := parseExpect(expect)
	if err != nil {
		return err
	}
	val, found := lookupPath(doc, segs)
	if cond.eval(val, found) {
		return nil
	}
	if !found {
		return fmt.Errorf("json path %s not found", path)
	}
	// The value is deliberately not quoted: a probe detail travels to the
	// hub and is shown to every viewer, and the response belongs to the
	// probed service. Its type is enough to tell a wrong path from a
	// wrong value.
	return fmt.Errorf("json condition failed: %s %s (got %s)", path, cond, jsonType(val))
}

// ExtractJSON returns the value at path as text, for use as a variable in
// later steps of a multistep probe.
func ExtractJSON(body []byte, path string) (string, error) {
	if _, err := parsePath(path); err != nil {
		return "", err
	}
	doc, err := decodeJSON(body)
	if err != nil {
		return "", err
	}
	return extractDoc(doc, path)
}

// extractDoc is ExtractJSON on a decoded document.
func extractDoc(doc any, path string) (string, error) {
	segs, err := parsePath(path)
	if err != nil {
		return "", err
	}
	val, found := lookupPath(doc, segs)
	if !found {
		return "", fmt.Errorf("json path %s not found", path)
	}
	return jsonString(val), nil
}
