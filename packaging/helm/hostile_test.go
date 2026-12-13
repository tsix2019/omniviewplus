package helm

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// valuePath is a path into values.yaml: string keys and list indexes.
type valuePath []any

func (p valuePath) String() string {
	var b strings.Builder
	for _, e := range p {
		switch e := e.(type) {
		case string:
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			b.WriteString(e)
		case int:
			b.WriteString("[" + strconv.Itoa(e) + "]")
		}
	}
	return b.String()
}

// stringValues returns the path of every string in values.yaml, list items
// included, so that a string setting added later is covered too.
func stringValues(t *testing.T) []valuePath {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(chartDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := yaml.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	var out []valuePath
	var walk func(p valuePath, v any)
	walk = func(p valuePath, v any) {
		switch v := v.(type) {
		case string:
			out = append(out, slices.Clone(p))
		case map[string]any:
			for k, x := range v {
				walk(append(p, k), x)
			}
		case []any:
			for i, x := range v {
				walk(append(p, i), x)
			}
		}
	}
	walk(nil, v)
	slices.SortFunc(out, func(a, b valuePath) int { return strings.Compare(a.String(), b.String()) })
	return out
}

// hostileBase enables every part of the chart, so that every string value is
// used somewhere in the render.
func hostileBase() map[string]any {
	return map[string]any{
		"hub": map[string]any{
			"publicUrl":      "https://mon.example.com",
			"trustedProxies": "10.0.0.0/8",
			"envFromSecret":  "hub-env",
			"ingress":        map[string]any{"enabled": true, "className": "nginx", "tlsSecretName": "mon-tls"},
			"persistence":    map[string]any{"storageClass": "fast"},
		},
		"agent": map[string]any{"enabled": true, "enrollToken": testToken, "hubUrl": "https://mon.example.com"},
	}
}

// set puts v at p in m, creating maps and replacing a list with a list that
// holds v at the index.
func set(m map[string]any, p valuePath, v string) {
	cur := m
	for i, e := range p {
		k := e.(string)
		if i == len(p)-1 {
			cur[k] = v
			return
		}
		if idx, ok := p[i+1].(int); ok && i+1 == len(p)-1 {
			list := make([]any, idx+1)
			for j := range list {
				list[j] = "ReadWriteOnce"
			}
			list[idx] = v
			cur[k] = list
			return
		}
		next, ok := cur[k].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[k] = next
		}
		cur = next
	}
}

// hostilePayloads try to break out of a YAML scalar: a newline followed by a
// key at every indentation a value sits at in the templates, a new document,
// quotes, flow and comment characters, template syntax, system paths, and
// random strings that always hold a newline.
func hostilePayloads() []string {
	var p []string
	for n := 0; n <= 14; n += 2 {
		ind := strings.Repeat(" ", n)
		p = append(p, "x\n"+ind+"hostIPC: true\n"+ind+"ovpInjected: true")
	}
	p = append(p,
		"x\n---\napiVersion: v1\nkind: Pod\nmetadata:\n  name: ovp-injected",
		`x" hostIPC: "true`, "x'y", "x: y", "- x", "#x", "{x: y}", "[x]", "&a x", "*a",
		"{{ .Release.Name }}", "x\ty", " x", "x ", "/var/lib", "/", "../../etc", "",
	)
	rng := rand.New(rand.NewPCG(3, 4))
	const alphabet = "aZ09/.:-_ \t\"'{}[]#&*!|>%@`,\\"
	for range 6 {
		b := make([]byte, 16)
		for i := range b {
			b[i] = alphabet[rng.IntN(len(alphabet))]
		}
		b[rng.IntN(len(b))] = '\n'
		p = append(p, string(b))
	}
	return p
}

// injectedKeys must never become keys of a rendered manifest.
var injectedKeys = []string{"hostIPC", "shareProcessNamespace", "ovpInjected"}

// Every string value of values.yaml, set one at a time to a hostile value,
// either makes rendering fail or renders manifests that pass every check of
// checkAll (allow-lists, no privileges, the hub and agent models) with no
// injected key and no extra document. Review finding I2.
func TestHostileValues(t *testing.T) {
	helmPath(t)
	paths := stringValues(t)
	if len(paths) < 20 {
		t.Fatalf("found %d string values in values.yaml; the walk is broken", len(paths))
	}
	payloads := hostilePayloads()
	for _, p := range paths {
		t.Run(p.String(), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			rendered := 0
			for i, payload := range payloads {
				vals := hostileBase()
				set(vals, p, payload)
				b, err := yaml.Marshal(vals)
				if err != nil {
					t.Fatal(err)
				}
				file := filepath.Join(dir, strconv.Itoa(i)+".yaml")
				if err := os.WriteFile(file, b, 0o600); err != nil {
					t.Fatal(err)
				}
				out, _, err := helmTemplate(t, "-f", file)
				if err != nil {
					continue // refused: harmless
				}
				rendered++
				where := p.String() + "=" + strconv.Quote(payload)
				ms, err := decode(out)
				if err != nil {
					t.Errorf("%s: the render is not YAML: %v", where, err)
					continue
				}
				checkAll(t, where, out, ms)
				for _, m := range ms {
					walkKeys(m.node, func(k string) {
						if slices.Contains(injectedKeys, k) {
							t.Errorf("%s: %s %s has the injected key %s", where, m.Kind, m.Metadata.Name, k)
						}
					})
					if m.Metadata.Name == "ovp-injected" {
						t.Errorf("%s: an injected %s was rendered", where, m.Kind)
					}
				}
				for _, kind := range []string{"StatefulSet", "Service", "Ingress", "Secret", "DaemonSet"} {
					if n := len(byKind(ms, kind)); n > 1 {
						t.Errorf("%s: %d %s manifests", where, n, kind)
					}
				}
			}
			t.Logf("%d of %d hostile values rendered (the rest were refused)", rendered, len(payloads))
		})
	}
}

// walkKeys calls fn with every mapping key of the tree.
func walkKeys(n *yaml.Node, fn func(string)) {
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			fn(n.Content[i].Value)
		}
	}
	for _, c := range n.Content {
		walkKeys(c, fn)
	}
}

// The values of the review's probes are refused outright.
func TestRefusesReviewProbes(t *testing.T) {
	agent := []string{"--set", "agent.enabled=true", "--set", "agent.existingSecret=s"}
	for _, p := range []string{"/var/lib", "/", "/etc", "/root", "/home", "/usr", "/var/lib/ovp-agent", "/var/lib/ovp-agent-k8s/..", "/var/lib/ovp-agent-k8s/a/b"} {
		refuse(t, "agent.state.hostPath must be /var/lib/ovp-agent-k8s", "", append(slices.Clone(agent), "--set", "agent.state.hostPath="+p)...)
	}
	render(t, append(slices.Clone(agent), "--set", "agent.state.hostPath=/var/lib/ovp-agent-k8s/cluster-a")...)
	refuse(t, "hub.extraEnv: OVP_MASTER_KEY holds a secret", "supersecret",
		"--set", "hub.extraEnv[0].name=OVP_MASTER_KEY", "--set", "hub.extraEnv[0].value=supersecret")
	for _, name := range []string{"OVP_BACKUP_S3_SECRET_KEY", "OVP_BACKUP_S3_ACCESS_KEY", "MY_PASSWORD", "OVP_ENROLL_TOKEN"} {
		refuse(t, "holds a secret", "supersecret", append(slices.Clone(agent),
			"--set", "agent.extraEnv[0].name="+name, "--set", "agent.extraEnv[0].value=supersecret")...)
	}
	refuse(t, "agent.podAnnotations must not set AppArmor or seccomp profiles", "",
		append(slices.Clone(agent), "--set", `agent.podAnnotations.container\.apparmor\.security\.beta\.kubernetes\.io/agent=unconfined`)...)
	refuse(t, "hub.podAnnotations must not set AppArmor or seccomp profiles", "",
		"--set", `hub.podAnnotations.seccomp\.security\.alpha\.kubernetes\.io/pod=unconfined`)
}
