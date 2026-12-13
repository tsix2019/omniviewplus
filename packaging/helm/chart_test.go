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

	hubImage   = "ghcr.io/tsix2019/omniviewplus-hub"
	agentImage = "ghcr.io/tsix2019/omniviewplus-agent"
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

// imageRef is a tag or a digest after the repository.
var imageRef = regexp.MustCompile(`^(:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}|@sha256:[a-f0-9]{64})$`)

// isImage reports whether image is repo with a tag or a digest.
func isImage(image, repo string) bool {
	rest, ok := strings.CutPrefix(image, repo)
	return ok && imageRef.MatchString(rest)
}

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
			// packaging/nas's isSecretVar: *_FILE names hold a path.
			if (slices.Contains(secretEnv, e.Name) || (secretName.MatchString(e.Name) && !strings.HasSuffix(e.Name, "_FILE"))) && e.Value != nil {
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
	if !isImage(c.Image, hubImage) {
		t.Errorf("%s: image %q is not %s:<tag> or %s@sha256:<digest>", where, c.Image, hubImage, hubImage)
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

// The agent's view of the node, as in deploy/docker-compose.yml (decision
// P3-g, pre-flight A11): HOST_* point at read-only host mounts, and the root
// mount follows mounts the node makes later (HostToContainer is Compose's
// rslave). TestAgentMatchesDeployCompose ties both to the Compose file.
var (
	agentHostEnv = map[string]string{
		"HOST_PROC": "/host/proc",
		"HOST_SYS":  "/host/sys",
		"HOST_ETC":  "/host/root/etc",
		"HOST_ROOT": "/host/root",
	}
	// agentMounts in Compose notation: host path, container path, options.
	agentMounts = []string{"/proc:/host/proc:ro", "/sys:/host/sys:ro", "/:/host/root:ro,rslave"}
)

const (
	// agentStateDir is the agent image's OVP_STATE_DIR.
	agentStateDir = "/var/lib/ovp-agent"
	// agentStateHostDir is the default hostPath behind it (decision P3-n):
	// not /var/lib/ovp-agent, the state directory of a native install on
	// the same node (pre-flight B11).
	agentStateHostDir = "/var/lib/ovp-agent-k8s"
)

// agentStateScript is the only thing that runs as root: it hands a state
// directory the kubelet created (root, 0755, empty) to the agent's user. It
// needs CHOWN for chown; chmod runs while root still owns the directory, so
// FOWNER is not needed. A directory with contents, one it cannot list, or one
// that belongs to another user (chmod fails) stops the pod instead of being
// taken over. TestStateScript runs it against fake tools.
const agentStateScript = `d=/var/lib/ovp-agent; if [ "$(stat -c %u:%g "$d")" != 10001:10001 ]; then e=$(ls -A "$d") || { echo "cannot list $d: not taking it over" >&2; exit 1; }; [ -z "$e" ] || { echo "$d is not empty and not owned by 10001: not taking it over" >&2; exit 1; }; chmod 0700 "$d" && chown 10001:10001 "$d"; fi`

// agentStateHostPath is what agent.state.hostPath may be: the chart's own
// directory or one directory below it (the template refuses anything else).
var agentStateHostPath = regexp.MustCompile(`^/var/lib/ovp-agent-k8s(/[A-Za-z0-9][A-Za-z0-9._-]*)?$`)

// checkAgent checks the agent DaemonSet: host network and PID namespace, the
// agent image as user 10001 without privileges or added capabilities, the
// host mounts of agentMounts read-only plus one writable state directory,
// HOST_* as agentHostEnv, a hub address without user info and the enrollment
// token from a Secret. An init container may only run agentStateScript, as
// root with CHOWN alone, on the state directory.
func checkAgent(t *testing.T, where string, m manifest) {
	t.Helper()
	p := m.Spec.Template.Spec
	if !p.HostNetwork || !p.HostPID || p.DNSPolicy != "ClusterFirstWithHostNet" {
		t.Errorf("%s: hostNetwork=%v hostPID=%v dnsPolicy=%q, want true, true, ClusterFirstWithHostNet", where, p.HostNetwork, p.HostPID, p.DNSPolicy)
	}
	if sc := p.SecurityContext; sc != nil && (sc.RunAsUser != nil || sc.RunAsNonRoot != nil || sc.FSGroup != nil) {
		t.Errorf("%s: the pod securityContext sets users; set them per container", where)
	}
	if len(p.Containers) != 1 {
		t.Fatalf("%s: %d containers, want 1", where, len(p.Containers))
	}
	c := p.Containers[0]
	if c.Name != "agent" || !isImage(c.Image, agentImage) || len(c.Command) > 0 {
		t.Errorf("%s: container %s, image %q, command %v; want agent, %s..., the image's command", where, c.Name, c.Image, c.Command, agentImage)
	}
	if sc := c.SecurityContext; sc == nil || sc.RunAsNonRoot == nil || !*sc.RunAsNonRoot || sc.RunAsUser == nil || *sc.RunAsUser != imageUID ||
		(sc.Capabilities != nil && len(sc.Capabilities.Add) > 0) {
		t.Errorf("%s: agent securityContext %+v, want runAsNonRoot, user %d, no added capabilities", where, sc, imageUID)
	}

	// Volumes: exactly the host mounts and the state directory.
	vols := map[string]volume{}
	for _, v := range p.Volumes {
		vols[v.Name] = v
	}
	var got []string
	stateRW := false
	for _, vm := range c.VolumeMounts {
		v, ok := vols[vm.Name]
		switch {
		case !ok:
			t.Errorf("%s: mount %s has no volume", where, vm.Name)
		case vm.MountPath == agentStateDir:
			stateRW = !vm.ReadOnly && vm.MountPropagation == ""
			if v.EmptyDir == nil && (v.HostPath == nil || !agentStateHostPath.MatchString(v.HostPath.Path) || v.HostPath.Type != "DirectoryOrCreate") {
				t.Errorf("%s: the state volume is %+v, want an emptyDir or hostPath %s[/<dir>] (DirectoryOrCreate)", where, v, agentStateHostDir)
			}
		case v.HostPath == nil:
			t.Errorf("%s: %s on %s is not a host mount", where, vm.Name, vm.MountPath)
		default:
			opts := ""
			if vm.ReadOnly {
				opts = "ro"
			}
			switch vm.MountPropagation {
			case "":
			case "HostToContainer":
				opts += ",rslave"
			default:
				opts += ",propagation=" + vm.MountPropagation
			}
			got = append(got, v.HostPath.Path+":"+vm.MountPath+":"+opts)
		}
	}
	if !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(agentMounts))) {
		t.Errorf("%s: host mounts %v, want exactly %v", where, got, agentMounts)
	}
	if !stateRW {
		t.Errorf("%s: no writable mount on %s (it keeps the device token)", where, agentStateDir)
	}
	if len(p.Volumes) != len(c.VolumeMounts) {
		t.Errorf("%s: %d volumes for %d mounts; every volume is mounted by the agent", where, len(p.Volumes), len(c.VolumeMounts))
	}

	// Environment.
	env := map[string]envVar{}
	for _, e := range c.Env {
		env[e.Name] = e
	}
	for k, want := range agentHostEnv {
		if e := env[k]; e.Value == nil || *e.Value != want {
			t.Errorf("%s: %s is not %q", where, k, want)
		}
	}
	if e := env["OVP_HUB"]; e.Value == nil || *e.Value == "" || strings.Contains(*e.Value, "@") {
		t.Errorf("%s: OVP_HUB is missing, empty or holds user info", where)
	}
	if e := env["OVP_ENROLL_TOKEN"]; e.ValueFrom == nil || e.ValueFrom.SecretKeyRef == nil || e.ValueFrom.SecretKeyRef.Name == "" {
		t.Errorf("%s: OVP_ENROLL_TOKEN does not come from a Secret", where)
	}
	if _, ok := env["OVP_INSTALL_TYPE"]; ok {
		t.Errorf("%s: OVP_INSTALL_TYPE is set; the image's docker keeps the agent from upgrading itself", where)
	}

	// The init container.
	switch len(p.InitContainers) {
	case 0:
		if v := vols["state"]; v.HostPath != nil {
			t.Errorf("%s: a hostPath state directory without the init container that hands it to user %d", where, imageUID)
		}
	case 1:
		ic := p.InitContainers[0]
		sc := ic.SecurityContext
		if ic.Image != c.Image || !slices.Equal(ic.Command, []string{"/bin/sh", "-c", agentStateScript}) {
			t.Errorf("%s: init container %s runs %v in %q; want agentStateScript in the agent image", where, ic.Name, ic.Command, ic.Image)
		}
		if sc == nil || sc.RunAsUser == nil || *sc.RunAsUser != 0 || sc.Capabilities == nil || !slices.Equal(sc.Capabilities.Add, []string{"CHOWN"}) {
			t.Errorf("%s: init container securityContext %+v; want root with CHOWN as the only capability", where, sc)
		}
		if len(ic.Env)+len(ic.EnvFrom) != 0 || len(ic.VolumeMounts) != 1 || ic.VolumeMounts[0].Name != "state" || ic.VolumeMounts[0].MountPath != agentStateDir {
			t.Errorf("%s: init container has env %v and mounts %+v; want no env and only the state directory", where, ic.Env, ic.VolumeMounts)
		}
	default:
		t.Errorf("%s: %d init containers, want at most 1", where, len(p.InitContainers))
	}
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

const testToken = "ovp_enr_0123456789abcdefghijABCDEFGHIJ_-0123456789x"

func TestAgentRenders(t *testing.T) {
	for _, args := range [][]string{
		{"--set", "agent.enabled=true", "--set", "agent.enrollToken=" + testToken},
		{"-f", filepath.Join(chartDir, "ci", "agent-values.yaml")},
		{"--set", "hub.enabled=false", "--set", "agent.enabled=true", "--set", "agent.hubUrl=https://mon.example.com",
			"--set", "agent.existingSecret=ovp-enroll", "--set", "agent.secretKey=token", "--set", "agent.state.hostPath="},
		{"--set", "agent.enabled=true", "--set", "agent.existingSecret=ovp-enroll", "--set", "fullnameOverride=mon",
			"--set", "agent.extraEnv[0].name=OVP_COLLECTORS", "--set", "agent.extraEnv[0].value=all",
			"--set", "agent.podAnnotations.a=b", "--set", "imagePullSecrets[0].name=reg"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			ms := render(t, args...)
			one(t, ms, "DaemonSet")
		})
	}
}

func TestAgentDefaults(t *testing.T) {
	ms := render(t, "--set", "agent.enabled=true", "--set", "agent.enrollToken="+testToken)
	ds := one(t, ms, "DaemonSet")
	if ds.Metadata.Name != "ovp-omniviewplus-agent" || ds.Metadata.Labels["app.kubernetes.io/component"] != "agent" {
		t.Errorf("DaemonSet %s with labels %v", ds.Metadata.Name, ds.Metadata.Labels)
	}
	p := ds.Spec.Template.Spec
	env := map[string]envVar{}
	for _, e := range p.Containers[0].Env {
		env[e.Name] = e
	}
	if v := env["OVP_HUB"].Value; v == nil || *v != "http://ovp-omniviewplus-hub.monitoring.svc:4399" {
		t.Errorf("OVP_HUB = %v, want the release's hub Service", v)
	}
	if ref := env["OVP_ENROLL_TOKEN"].ValueFrom.SecretKeyRef; ref.Name != "ovp-omniviewplus-agent" || ref.Key != "enroll-token" {
		t.Errorf("OVP_ENROLL_TOKEN from %s/%s, want ovp-omniviewplus-agent/enroll-token", ref.Name, ref.Key)
	}
	sec := one(t, ms, "Secret")
	if sec.Metadata.Name != "ovp-omniviewplus-agent" || sec.StringData["enroll-token"] != testToken {
		t.Errorf("Secret %s does not hold the token under enroll-token", sec.Metadata.Name)
	}
	if len(ds.Spec.Template.Metadata.Annotations) != 0 {
		t.Errorf("pod annotations %v; the token must not show up in the pod spec, not even hashed", ds.Spec.Template.Metadata.Annotations)
	}
	found := false
	for _, v := range p.Volumes {
		found = found || (v.Name == "state" && v.HostPath != nil && v.HostPath.Path == agentStateHostDir)
	}
	if !found || len(p.InitContainers) != 1 {
		t.Errorf("the state directory is not hostPath %s with its init container", agentStateHostDir)
	}
}

func TestAgentRefuses(t *testing.T) {
	refuse(t, "agent.enabled needs an enrollment token", "", "--set", "agent.enabled=true")
	refuse(t, "agent.hubUrl is required when hub.enabled is false", "",
		"--set", "hub.enabled=false", "--set", "agent.enabled=true", "--set", "agent.existingSecret=ovp-enroll")
	// Decision P3-r.
	for _, u := range []string{"https://agent:s3cr3t-pw@mon.example.com", "s3cr3t-pw@mon.example.com:4399"} {
		refuse(t, "agent.hubUrl must not contain a user name or password", "s3cr3t-pw",
			"--set", "agent.enabled=true", "--set", "agent.existingSecret=ovp-enroll", "--set", "agent.hubUrl="+u)
	}
}

// The host env and mounts are those of the agent service in
// deploy/docker-compose.yml (commented out there), both ways.
func TestAgentMatchesDeployCompose(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "deploy", "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var block []string
	in := false
	for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if l == "  # agent:" {
			in = true
		} else if in && !strings.HasPrefix(l, "  #") {
			break
		}
		if in {
			block = append(block, strings.TrimPrefix(strings.TrimPrefix(l, "  #"), " "))
		}
	}
	var c struct {
		Services map[string]struct {
			Environment map[string]string `yaml:"environment"`
			Volumes     []string          `yaml:"volumes"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte("services:\n  "+strings.Join(block, "\n  ")+"\n"), &c); err != nil {
		t.Fatalf("deploy/docker-compose.yml agent block: %v", err)
	}
	ref, ok := c.Services["agent"]
	if !ok {
		t.Fatal("deploy/docker-compose.yml: no commented-out agent service")
	}
	host := map[string]string{}
	for k, v := range ref.Environment {
		if strings.HasPrefix(k, "HOST_") {
			host[k] = v
		}
	}
	if !maps.Equal(host, agentHostEnv) {
		t.Errorf("HOST_* variables: deploy/docker-compose.yml has %v, the chart test has %v", host, agentHostEnv)
	}
	var mounts []string
	for _, v := range ref.Volumes {
		if !strings.HasSuffix(v, ":"+agentStateDir) {
			mounts = append(mounts, v)
		}
	}
	if !slices.Equal(slices.Sorted(slices.Values(mounts)), slices.Sorted(slices.Values(agentMounts))) {
		t.Errorf("host mounts: deploy/docker-compose.yml has %v, the chart test has %v", mounts, agentMounts)
	}
}
