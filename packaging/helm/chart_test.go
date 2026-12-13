package helm

// The tests render the chart with helm and decode every manifest. Each
// workload's pod spec, containers and security contexts may only use the
// keys of the allow-lists below (as packaging/nas does for Compose files), so
// a new privilege can't slip in unnoticed: a key that is not listed fails
// the test until it is added here on purpose, with a check for it.
//
// helm must be on PATH (3.8 or newer). Without it the tests skip, unless
// OVP_TEST_HELM is set, which makes a missing helm fail them. Nothing here
// contacts a cluster or the network.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	chartDir    = "omniviewplus"
	kubeVersion = "1.31.0"
	release     = "ovp"
	namespace   = "monitoring"

	hubImage   = "ghcr.io/tsix2019/omniviewplus-hub:"
	agentImage = "ghcr.io/tsix2019/omniviewplus-agent:"
	// imageUID is the user both images run as (deploy/Dockerfile.*).
	imageUID = 10001
)

// Allow-lists of the keys a workload may use.
var (
	allowedPodKeys = []string{
		"automountServiceAccountToken", "enableServiceLinks", "imagePullSecrets",
		"securityContext", "initContainers", "containers", "volumes",
		"nodeSelector", "tolerations", "affinity",
		// The agent only; checkAgent checks their values, checkHub that the
		// hub has none of them.
		"hostNetwork", "hostPID", "dnsPolicy",
	}
	allowedPodSecurityKeys = []string{
		"runAsNonRoot", "runAsUser", "runAsGroup", "fsGroup", "fsGroupChangePolicy", "seccompProfile",
	}
	allowedContainerKeys = []string{
		"name", "image", "imagePullPolicy", "command", "env", "envFrom", "ports",
		"startupProbe", "livenessProbe", "readinessProbe",
		"securityContext", "resources", "volumeMounts",
	}
	allowedContainerSecurityKeys = []string{
		"runAsNonRoot", "runAsUser", "runAsGroup", "allowPrivilegeEscalation",
		"readOnlyRootFilesystem", "capabilities",
	}
	allowedVolumeKeys = []string{"name", "emptyDir", "persistentVolumeClaim", "hostPath"}
)

// Secrets: a rendered manifest holds a token only in a Secret.
var (
	// secretEnv are the agent and hub variables that carry a secret; they
	// may only come from a Secret (valueFrom or envFrom).
	secretEnv  = []string{"OVP_TOKEN", "OVP_ENROLL_TOKEN", "OVP_MASTER_KEY", "OVP_BACKUP_S3_ACCESS_KEY", "OVP_BACKUP_S3_SECRET_KEY"}
	secretName = regexp.MustCompile(`TOKEN|SECRET|PASSWORD|PASSWD|PRIVATE`)
	tokenShape = regexp.MustCompile(`ovp_(dev|enr|pat)_[A-Za-z0-9_-]{16,}`)
)

// Kubernetes types, only the fields the checks read.
type (
	manifest struct {
		Kind     string `yaml:"kind"`
		Metadata struct {
			Name   string            `yaml:"name"`
			Labels map[string]string `yaml:"labels"`
		} `yaml:"metadata"`
		Spec struct {
			Replicas *int `yaml:"replicas"`
			Template struct {
				Metadata struct {
					Annotations map[string]string `yaml:"annotations"`
				} `yaml:"metadata"`
				Spec podSpec `yaml:"spec"`
			} `yaml:"template"`
			VolumeClaimTemplates []any `yaml:"volumeClaimTemplates"`
		} `yaml:"spec"`
		StringData map[string]string `yaml:"stringData"`

		node *yaml.Node
	}
	podSpec struct {
		AutomountServiceAccountToken *bool               `yaml:"automountServiceAccountToken"`
		EnableServiceLinks           *bool               `yaml:"enableServiceLinks"`
		HostNetwork                  bool                `yaml:"hostNetwork"`
		HostPID                      bool                `yaml:"hostPID"`
		DNSPolicy                    string              `yaml:"dnsPolicy"`
		SecurityContext              *podSecurityContext `yaml:"securityContext"`
		InitContainers               []container         `yaml:"initContainers"`
		Containers                   []container         `yaml:"containers"`
		Volumes                      []volume            `yaml:"volumes"`
	}
	podSecurityContext struct {
		RunAsNonRoot   *bool  `yaml:"runAsNonRoot"`
		RunAsUser      *int64 `yaml:"runAsUser"`
		RunAsGroup     *int64 `yaml:"runAsGroup"`
		FSGroup        *int64 `yaml:"fsGroup"`
		SeccompProfile *struct {
			Type string `yaml:"type"`
		} `yaml:"seccompProfile"`
	}
	container struct {
		Name            string             `yaml:"name"`
		Image           string             `yaml:"image"`
		Command         []string           `yaml:"command"`
		Env             []envVar           `yaml:"env"`
		EnvFrom         []map[string]any   `yaml:"envFrom"`
		SecurityContext *containerSecurity `yaml:"securityContext"`
		VolumeMounts    []volumeMount      `yaml:"volumeMounts"`
		StartupProbe    *probe             `yaml:"startupProbe"`
		LivenessProbe   *probe             `yaml:"livenessProbe"`
		ReadinessProbe  *probe             `yaml:"readinessProbe"`
	}
	envVar struct {
		Name      string  `yaml:"name"`
		Value     *string `yaml:"value"`
		ValueFrom *struct {
			SecretKeyRef *struct {
				Name string `yaml:"name"`
				Key  string `yaml:"key"`
			} `yaml:"secretKeyRef"`
		} `yaml:"valueFrom"`
	}
	containerSecurity struct {
		RunAsNonRoot             *bool  `yaml:"runAsNonRoot"`
		RunAsUser                *int64 `yaml:"runAsUser"`
		AllowPrivilegeEscalation *bool  `yaml:"allowPrivilegeEscalation"`
		ReadOnlyRootFilesystem   *bool  `yaml:"readOnlyRootFilesystem"`
		Capabilities             *struct {
			Add  []string `yaml:"add"`
			Drop []string `yaml:"drop"`
		} `yaml:"capabilities"`
	}
	volumeMount struct {
		Name             string `yaml:"name"`
		MountPath        string `yaml:"mountPath"`
		ReadOnly         bool   `yaml:"readOnly"`
		MountPropagation string `yaml:"mountPropagation"`
	}
	volume struct {
		Name     string `yaml:"name"`
		HostPath *struct {
			Path string `yaml:"path"`
			Type string `yaml:"type"`
		} `yaml:"hostPath"`
		EmptyDir              any `yaml:"emptyDir"`
		PersistentVolumeClaim *struct {
			ClaimName string `yaml:"claimName"`
		} `yaml:"persistentVolumeClaim"`
	}
	probe struct {
		HTTPGet *struct {
			Path string `yaml:"path"`
		} `yaml:"httpGet"`
	}
)

// helmPath returns helm's path or skips the test (fails it with OVP_TEST_HELM).
func helmPath(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("helm")
	if err != nil {
		if os.Getenv("OVP_TEST_HELM") != "" {
			t.Fatal("helm not found, and OVP_TEST_HELM is set")
		}
		t.Skip("helm not found; packaging/helm/test.sh and CI run these renders")
	}
	return p
}

// helmTemplate runs helm template on the chart with args and returns stdout
// and stderr.
func helmTemplate(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	cmd := exec.Command(helmPath(t), append([]string{"template", release, chartDir,
		"--namespace", namespace, "--kube-version", kubeVersion}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// render renders the chart, decodes every manifest and runs checkAll on the
// result, so every render of every test is checked.
func render(t *testing.T, args ...string) []manifest {
	t.Helper()
	out, stderr, err := helmTemplate(t, args...)
	if err != nil {
		t.Fatalf("helm template %v: %v\n%s", args, err, stderr)
	}
	ms, err := decode(out)
	if err != nil {
		t.Fatalf("helm template %v: %v", args, err)
	}
	checkAll(t, fmt.Sprint(args), out, ms)
	return ms
}

// refuse checks that rendering with args fails with want in the error and
// without secret (a value that must not be echoed) anywhere in the output.
func refuse(t *testing.T, want, secret string, args ...string) {
	t.Helper()
	out, stderr, err := helmTemplate(t, args...)
	if err == nil {
		t.Fatalf("helm template %v succeeded; want an error containing %q", args, want)
	}
	if !strings.Contains(stderr, want) {
		t.Errorf("helm template %v: error lacks %q:\n%s", args, want, stderr)
	}
	if secret != "" && strings.Contains(out+stderr, secret) {
		t.Errorf("helm template %v: the output repeats %q", args, secret)
	}
}

func decode(out string) ([]manifest, error) {
	var ms []manifest
	dec := yaml.NewDecoder(strings.NewReader(out))
	for {
		var n yaml.Node
		err := dec.Decode(&n)
		if errors.Is(err, io.EOF) {
			return ms, nil
		}
		if err != nil {
			return nil, err
		}
		if len(n.Content) == 0 || n.Content[0].Kind != yaml.MappingNode {
			continue // an empty document between "---" lines
		}
		var m manifest
		if err := n.Decode(&m); err != nil {
			return nil, err
		}
		m.node = n.Content[0]
		ms = append(ms, m)
	}
}

func byKind(ms []manifest, kind string) []manifest {
	var out []manifest
	for _, m := range ms {
		if m.Kind == kind {
			out = append(out, m)
		}
	}
	return out
}

func one(t *testing.T, ms []manifest, kind string) manifest {
	t.Helper()
	got := byKind(ms, kind)
	if len(got) != 1 {
		t.Fatalf("%d %s manifests, want 1", len(got), kind)
	}
	return got[0]
}

func mapValue(m *yaml.Node, path ...string) *yaml.Node {
	for _, key := range path {
		if m == nil || m.Kind != yaml.MappingNode {
			return nil
		}
		var next *yaml.Node
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == key {
				next = m.Content[i+1]
			}
		}
		m = next
	}
	return m
}

func checkKeys(t *testing.T, where string, m *yaml.Node, allowed []string) {
	t.Helper()
	if m == nil {
		return
	}
	if m.Kind != yaml.MappingNode {
		t.Errorf("%s: not a mapping", where)
		return
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if k := m.Content[i].Value; !slices.Contains(allowed, k) {
			t.Errorf("%s: key %q is not allowed (packaging/helm/chart_test.go allow-lists)", where, k)
		}
	}
}

// walkScalars calls fn with every scalar of the tree with its key, if any.
func walkScalars(n *yaml.Node, key string, fn func(key, value string)) {
	switch n.Kind {
	case yaml.ScalarNode:
		fn(key, n.Value)
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			fn("", n.Content[i].Value)
			walkScalars(n.Content[i+1], n.Content[i].Value, fn)
		}
	default:
		for _, c := range n.Content {
			walkScalars(c, key, fn)
		}
	}
}

// checkAll checks every manifest of a render:
//   - nothing anywhere sets privileged, hostIPC or adds SYS_ADMIN-like power
//     through the allow-lists;
//   - every workload passes the key allow-lists and checkHub or checkAgent;
//   - a token-shaped string appears only in a Secret.
func checkAll(t *testing.T, where string, out string, ms []manifest) {
	t.Helper()
	for _, m := range ms {
		walkScalars(m.node, "", func(key, v string) {
			if (key == "privileged" || key == "hostIPC") && v == "true" {
				t.Errorf("%s: %s %s sets %s: true", where, m.Kind, m.Metadata.Name, key)
			}
			if tokenShape.MatchString(v) && m.Kind != "Secret" {
				t.Errorf("%s: %s %s holds something that looks like a token", where, m.Kind, m.Metadata.Name)
			}
		})
		switch m.Kind {
		case "StatefulSet", "DaemonSet":
			pod := mapValue(m.node, "spec", "template", "spec")
			w := where + ": " + m.Kind + " " + m.Metadata.Name
			checkKeys(t, w+": pod spec", pod, allowedPodKeys)
			checkKeys(t, w+": pod securityContext", mapValue(pod, "securityContext"), allowedPodSecurityKeys)
			for _, list := range []string{"initContainers", "containers"} {
				if l := mapValue(pod, list); l != nil {
					for _, c := range l.Content {
						name := mapValue(c, "name")
						cw := w + ": container " + name.Value
						checkKeys(t, cw, c, allowedContainerKeys)
						checkKeys(t, cw+": securityContext", mapValue(c, "securityContext"), allowedContainerSecurityKeys)
					}
				}
			}
			if v := mapValue(pod, "volumes"); v != nil {
				for _, vol := range v.Content {
					checkKeys(t, w+": volume "+mapValue(vol, "name").Value, vol, allowedVolumeKeys)
				}
			}
			checkPodCommon(t, w, m.Spec.Template.Spec)
			if m.Kind == "StatefulSet" {
				checkHub(t, w, m)
			} else {
				checkAgent(t, w, m)
			}
		case "Service", "Ingress", "Secret":
		default:
			t.Errorf("%s: unexpected %s %s; the chart renders StatefulSet, Service, Ingress, DaemonSet and Secret", where, m.Kind, m.Metadata.Name)
		}
	}
}

// checkPodCommon checks what both workloads share: no service account token,
// no service links, every container dropping every capability and never
// escalating, a read-only root file system, and secrets only from Secrets.
func checkPodCommon(t *testing.T, where string, p podSpec) {
	t.Helper()
	if p.AutomountServiceAccountToken == nil || *p.AutomountServiceAccountToken {
		t.Errorf("%s: automountServiceAccountToken is not false; neither workload talks to the Kubernetes API", where)
	}
	if p.EnableServiceLinks == nil || *p.EnableServiceLinks {
		t.Errorf("%s: enableServiceLinks is not false; service links can put OVP_* variables into the environment", where)
	}
	for _, c := range append(slices.Clone(p.InitContainers), p.Containers...) {
		cw := where + ": container " + c.Name
		sc := c.SecurityContext
		if sc == nil {
			t.Errorf("%s: no securityContext", cw)
			continue
		}
		if sc.AllowPrivilegeEscalation == nil || *sc.AllowPrivilegeEscalation {
			t.Errorf("%s: allowPrivilegeEscalation is not false", cw)
		}
		if sc.ReadOnlyRootFilesystem == nil || !*sc.ReadOnlyRootFilesystem {
			t.Errorf("%s: readOnlyRootFilesystem is not true", cw)
		}
		if sc.Capabilities == nil || !slices.Equal(sc.Capabilities.Drop, []string{"ALL"}) {
			t.Errorf("%s: capabilities do not drop ALL", cw)
		}
		for _, e := range c.Env {
			if (slices.Contains(secretEnv, e.Name) || secretName.MatchString(e.Name)) && e.Value != nil {
				t.Errorf("%s: %s has a literal value; it must come from a Secret", cw, e.Name)
			}
		}
	}
}

// checkHub checks the hub StatefulSet: one replica, the hub image as user
// 10001 with fsGroup 10001 on its volume, no host access of any kind, no
// added capabilities, probes on /healthz and data only in a claim or an
// emptyDir.
func checkHub(t *testing.T, where string, m manifest) {
	t.Helper()
	if m.Spec.Replicas == nil || *m.Spec.Replicas != 1 {
		t.Errorf("%s: replicas is not 1; the hub keeps its data in one SQLite database", where)
	}
	p := m.Spec.Template.Spec
	if p.HostNetwork || p.HostPID || p.DNSPolicy != "" {
		t.Errorf("%s: hostNetwork=%v hostPID=%v dnsPolicy=%q; the hub needs no host access", where, p.HostNetwork, p.HostPID, p.DNSPolicy)
	}
	sc := p.SecurityContext
	if sc == nil || sc.RunAsNonRoot == nil || !*sc.RunAsNonRoot || sc.RunAsUser == nil || *sc.RunAsUser != imageUID ||
		sc.FSGroup == nil || *sc.FSGroup != imageUID || sc.SeccompProfile == nil || sc.SeccompProfile.Type != "RuntimeDefault" {
		t.Errorf("%s: pod securityContext %+v, want runAsNonRoot, user and fsGroup %d, seccomp RuntimeDefault", where, sc, imageUID)
	}
	if len(p.InitContainers) != 0 || len(p.Containers) != 1 {
		t.Fatalf("%s: %d init containers and %d containers, want 0 and 1", where, len(p.InitContainers), len(p.Containers))
	}
	c := p.Containers[0]
	if !strings.HasPrefix(c.Image, hubImage) {
		t.Errorf("%s: image %q does not start with %q", where, c.Image, hubImage)
	}
	if c.SecurityContext != nil && c.SecurityContext.Capabilities != nil && len(c.SecurityContext.Capabilities.Add) > 0 {
		t.Errorf("%s: adds capabilities %v", where, c.SecurityContext.Capabilities.Add)
	}
	if len(c.Command) > 0 {
		t.Errorf("%s: overrides the image's command", where)
	}
	for name, pr := range map[string]*probe{"startup": c.StartupProbe, "liveness": c.LivenessProbe, "readiness": c.ReadinessProbe} {
		if pr == nil || pr.HTTPGet == nil || pr.HTTPGet.Path != "/healthz" {
			t.Errorf("%s: the %s probe is not GET /healthz", where, name)
		}
	}
	for _, v := range p.Volumes {
		if v.HostPath != nil {
			t.Errorf("%s: volume %s is a hostPath", where, v.Name)
		}
	}
	mounts := map[string]string{}
	for _, vm := range c.VolumeMounts {
		mounts[vm.MountPath] = vm.Name
	}
	if !maps.Equal(mounts, map[string]string{"/data": "data", "/tmp": "tmp"}) {
		t.Errorf("%s: mounts %v, want data on /data and tmp on /tmp", where, mounts)
	}
}

// checkAgent is completed by the agent DaemonSet task.
func checkAgent(t *testing.T, where string, m manifest) {
	t.Helper()
	t.Errorf("%s: the chart has no agent yet", where)
}

func TestHubRenders(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"--set", "hub.ingress.enabled=true", "--set", "hub.ingress.tlsSecretName=mon-tls",
			"--set", "hub.publicUrl=https://mon.example.com", "--set", "hub.trustedProxies=10.42.0.0/16"},
		{"--set", "hub.persistence.enabled=false"},
		{"--set", "hub.persistence.existingClaim=ovp-data"},
		{"--set", "hub.envFromSecret=ovp-hub-env", "--set", "hub.extraEnv[0].name=OVP_REPORT_INTERVAL",
			"--set", "hub.extraEnv[0].value=60s", "--set", "hub.resources.limits.memory=256Mi"},
		{"--set", "fullnameOverride=mon", "--set", "imagePullSecrets[0].name=reg"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			ms := render(t, args...)
			sts := one(t, ms, "StatefulSet")
			svc := one(t, ms, "Service")
			if svc.Metadata.Name != sts.Metadata.Name {
				t.Errorf("Service %s and StatefulSet %s differ in name", svc.Metadata.Name, sts.Metadata.Name)
			}
			if len(byKind(ms, "DaemonSet"))+len(byKind(ms, "Secret")) != 0 {
				t.Error("the agent is rendered although agent.enabled is false")
			}
		})
	}
}

func TestHubNamesAndStorage(t *testing.T) {
	ms := render(t)
	sts := one(t, ms, "StatefulSet")
	if sts.Metadata.Name != "ovp-omniviewplus-hub" {
		t.Errorf("StatefulSet %q, want ovp-omniviewplus-hub", sts.Metadata.Name)
	}
	if len(sts.Spec.VolumeClaimTemplates) != 1 {
		t.Errorf("%d volumeClaimTemplates, want 1", len(sts.Spec.VolumeClaimTemplates))
	}
	ms = render(t, "--set", "hub.persistence.existingClaim=ovp-data")
	sts = one(t, ms, "StatefulSet")
	if len(sts.Spec.VolumeClaimTemplates) != 0 {
		t.Error("volumeClaimTemplates with an existing claim")
	}
	found := false
	for _, v := range sts.Spec.Template.Spec.Volumes {
		found = found || (v.Name == "data" && v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == "ovp-data")
	}
	if !found {
		t.Error("the existing claim is not the data volume")
	}
}

// Decision P3-r: no user info in hub addresses, and the error does not
// repeat the address.
func TestRefusesUserInfoInPublicURL(t *testing.T) {
	for _, u := range []string{"https://admin:s3cr3t-pw@mon.example.com", "admin@mon.example.com", "http://s3cr3t-pw@10.0.0.1:4399/"} {
		refuse(t, "hub.publicUrl must not contain a user name or password", "s3cr3t-pw", "--set", "hub.publicUrl="+u)
	}
	// An "@" after the host is not user info.
	render(t, "--set", "hub.publicUrl=https://mon.example.com/a@b")
}

// The chart's files decode as YAML where they are YAML.
func TestChartFilesAreYAML(t *testing.T) {
	for _, f := range []string{"Chart.yaml", "values.yaml"} {
		b, err := os.ReadFile(filepath.Join(chartDir, f))
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if err := yaml.Unmarshal(b, &v); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}
