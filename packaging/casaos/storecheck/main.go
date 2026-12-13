// Command storecheck checks the CasaOS / ZimaOS app store archive that
// .github/workflows/nas.yml builds with a third-party action, before the
// release workflow attaches it, and again before the site serves it.
//
//	go run ./packaging/casaos/storecheck -version X.Y.Z -source DIR \
//	    -base-url https://tsix2019.github.io/omniviewplus/casaos casaos-store.tar.gz
//
// DIR is a copy of packaging/casaos from the release's commit after
// "set-version.sh X.Y.Z DIR": the pinned app files. The store must do what
// those files do and nothing else:
//
//   - The archive holds only regular files and directories, all below
//     casaos/, with clean relative names and no duplicates, and a non-empty
//     casaos/store.json. Nothing is unpacked to disk.
//   - Every .yml or .yaml file must equal one of DIR's YAML files, compared
//     as parsed YAML (so re-serialising is fine). The only difference allowed
//     is that the service-level x-casaos blocks may be missing (the v2 store
//     build strips them; Compose ignores them).
//   - Every .png must be a PNG (magic bytes) and byte-identical to a PNG of
//     DIR. No other picture type (no SVG).
//   - Every .json file is parsed. A mapping in it that has a "services" key
//     (an embedded Compose file) must have the same services (without
//     service-level x-casaos), volumes, networks, configs, secrets, include
//     and name as one of DIR's Compose files. Outside such mappings, keys
//     that change what a container does (build, privileged, entrypoint,
//     command, devices, ...) are refused.
//   - In every JSON and YAML file, every "image" key (any quoting, escapes,
//     aliases, merge keys) must name ghcr.io/tsix2019/omniviewplus-hub:X.Y.Z
//     or ghcr.io/tsix2019/omniviewplus-agent:X.Y.Z, and at least one image
//     must appear. Every URL-like string (with "://", or a javascript:,
//     data:, vbscript: or file: scheme) must start with the base URL and a
//     slash, or appear verbatim in DIR's files.
//
// It prints the images it found, or the first problem and exits 1.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	maxFile  = 16 << 20
	maxTotal = 64 << 20
	maxFiles = 4096
)

var (
	versionRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	pngMagic  = []byte("\x89PNG\r\n\x1a\n")
	// Compose keys that decide what a container runs or can reach. In a
	// JSON file they may appear only inside an embedded Compose file that
	// matches the source.
	// (volumes, ports and environment are left out: the CasaOS metadata
	// uses those names for descriptions, and they do nothing outside a
	// Compose file, whose services are compared as a whole.)
	composeKeys = map[string]bool{
		"build": true, "privileged": true, "entrypoint": true, "command": true,
		"volumes_from": true, "devices": true, "cap_add": true,
		"security_opt": true, "pid": true, "ipc": true, "network_mode": true,
		"userns_mode": true, "user": true, "driver_opts": true, "extends": true,
		"include": true, "configs": true, "secrets": true,
		"env_file": true, "cgroup": true,
	}
	// The top-level Compose keys compared for an embedded Compose file.
	composeTop = []string{"services", "volumes", "networks", "configs", "secrets", "include", "name"}
)

// config is what an archive is checked against.
type config struct {
	images  map[string]bool
	baseURL string
	// yamls holds the documents of each source YAML file, as parsed and
	// with the service-level x-casaos blocks removed.
	yamls       [][]any
	yamlsStrip  [][]any
	composes    []map[string]any
	strings     map[string]bool
	pngs        map[[32]byte]bool
	sourceFiles int
}

func main() {
	version := flag.String("version", "", "release version x.y.z")
	source := flag.String("source", "", "packaging/casaos of the release after set-version.sh")
	baseURL := flag.String("base-url", "", "the store's base URL")
	flag.Parse()
	if flag.NArg() != 1 || !versionRE.MatchString(*version) || *source == "" ||
		!strings.HasPrefix(*baseURL, "https://") || strings.HasSuffix(*baseURL, "/") {
		fmt.Fprintln(os.Stderr, "usage: storecheck -version X.Y.Z -source DIR -base-url https://HOST/PATH casaos-store.tar.gz")
		os.Exit(2)
	}
	cfg, err := loadSource(os.DirFS(*source), *version, *baseURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, "storecheck: source:", err)
		os.Exit(1)
	}
	f, err := os.Open(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "storecheck:", err)
		os.Exit(1)
	}
	defer f.Close()
	images, err := check(f, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "storecheck:", err)
		os.Exit(1)
	}
	fmt.Println("storecheck: images:", strings.Join(images, " "))
}

// loadSource reads the pinned app files: every .yml, .yaml, .json and .png
// below the root of fsys.
func loadSource(fsys fs.FS, version, baseURL string) (*config, error) {
	cfg := &config{
		images: map[string]bool{
			"ghcr.io/tsix2019/omniviewplus-hub:" + version:   true,
			"ghcr.io/tsix2019/omniviewplus-agent:" + version: true,
		},
		baseURL: baseURL,
		strings: map[string]bool{},
		pngs:    map[[32]byte]bool{},
	}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".yml" && ext != ".yaml" && ext != ".json" && ext != ".png" {
			return nil
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		cfg.sourceFiles++
		if ext == ".png" {
			cfg.pngs[sha256.Sum256(b)] = true
			return nil
		}
		nodes, err := parse(b)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		docs := make([]any, 0, len(nodes))
		for _, n := range nodes {
			collectStrings(n, cfg.strings, map[*yaml.Node]bool{})
			var v any
			if err := n.Decode(&v); err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
			docs = append(docs, v)
			if m, ok := v.(map[string]any); ok {
				if _, ok := m["services"]; ok {
					cfg.composes = append(cfg.composes, canonicalCompose(m))
				}
			}
		}
		if ext != ".json" {
			cfg.yamls = append(cfg.yamls, docs)
			cfg.yamlsStrip = append(cfg.yamlsStrip, stripAll(docs))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(cfg.composes) == 0 || len(cfg.pngs) == 0 {
		return nil, errors.New("no Compose file or no PNG found; is this packaging/casaos?")
	}
	return cfg, nil
}

// check reads the gzip-compressed tar archive r and returns the sorted,
// distinct images it names.
func check(r io.Reader, cfg *config) ([]string, error) {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("not a gzip archive: %w", err)
	}
	tr := tar.NewReader(zr)
	seen := map[string]bool{}
	found := map[string]bool{}
	var total int64
	hasStore := false
	for n := 0; ; n++ {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("not a tar archive: %w", err)
		}
		if n >= maxFiles {
			return nil, errors.New("too many entries")
		}
		name, err := cleanName(h.Name)
		if err != nil {
			return nil, err
		}
		if seen[name] {
			return nil, fmt.Errorf("%s: appears twice", name)
		}
		seen[name] = true
		switch h.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
		default:
			return nil, fmt.Errorf("%s: not a regular file or directory", name)
		}
		if name == "casaos" {
			return nil, errors.New("casaos: must be a directory")
		}
		if h.Size > maxFile {
			return nil, fmt.Errorf("%s: larger than %d bytes", name, maxFile)
		}
		total += h.Size
		if total > maxTotal {
			return nil, fmt.Errorf("the files are larger than %d bytes together", maxTotal)
		}
		b, err := io.ReadAll(io.LimitReader(tr, maxFile+1))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if name == "casaos/store.json" {
			hasStore = len(b) > 0
		}
		var ferr error
		switch strings.ToLower(path.Ext(name)) {
		case ".yml", ".yaml":
			ferr = checkYAML(b, cfg, found)
		case ".json":
			ferr = checkJSON(b, cfg, found)
		case ".png":
			switch {
			case !bytes.HasPrefix(b, pngMagic):
				ferr = errors.New("not a PNG")
			case !cfg.pngs[sha256.Sum256(b)]:
				ferr = errors.New("not one of the source's PNG files")
			}
		default:
			ferr = errors.New("unexpected file type (only .json, .yml, .yaml and .png)")
		}
		if ferr != nil {
			return nil, fmt.Errorf("%s: %w", name, ferr)
		}
	}
	if !hasStore {
		return nil, errors.New("casaos/store.json is missing or empty")
	}
	if len(found) == 0 {
		return nil, errors.New("the store names no image")
	}
	images := make([]string, 0, len(found))
	for i := range found {
		images = append(images, i)
	}
	sort.Strings(images)
	return images, nil
}

// cleanName returns the entry name without a trailing slash, or an error if
// it is not a clean relative path at or below casaos/.
func cleanName(raw string) (string, error) {
	name := strings.TrimSuffix(raw, "/")
	switch {
	case name == "" || strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\\x00"):
		return "", fmt.Errorf("%q: unsafe name", raw)
	case path.Clean(name) != name || name == ".." || strings.HasPrefix(name, "../"):
		return "", fmt.Errorf("%q: not a clean relative name", raw)
	case name != "casaos" && !strings.HasPrefix(name, "casaos/"):
		return "", fmt.Errorf("%q: outside casaos/", raw)
	}
	return name, nil
}

// parse returns every document of a YAML (or JSON) file.
func parse(b []byte) ([]*yaml.Node, error) {
	dec := yaml.NewDecoder(bytes.NewReader(b))
	var docs []*yaml.Node
	for {
		var doc yaml.Node
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return docs, nil
		}
		if err != nil {
			return nil, fmt.Errorf("does not parse: %w", err)
		}
		docs = append(docs, &doc)
	}
}

// checkYAML requires the file to equal one of the source's YAML files.
func checkYAML(b []byte, cfg *config, found map[string]bool) error {
	nodes, err := parse(b)
	if err != nil {
		return err
	}
	docs := make([]any, 0, len(nodes))
	for _, n := range nodes {
		if err := walk(n, cfg, found, false, map[*yaml.Node]bool{}); err != nil {
			return err
		}
		var v any
		if err := n.Decode(&v); err != nil {
			return fmt.Errorf("does not decode: %w", err)
		}
		docs = append(docs, v)
	}
	stripped := stripAll(docs)
	for i := range cfg.yamls {
		if reflect.DeepEqual(docs, cfg.yamls[i]) || reflect.DeepEqual(stripped, cfg.yamlsStrip[i]) {
			return nil
		}
	}
	return errors.New("differs from every YAML file of the source (only the release version and the service-level x-casaos may differ)")
}

// checkJSON checks a generated index file.
func checkJSON(b []byte, cfg *config, found map[string]bool) error {
	nodes, err := parse(b)
	if err != nil {
		return err
	}
	for _, n := range nodes {
		if err := walk(n, cfg, found, true, map[*yaml.Node]bool{}); err != nil {
			return err
		}
	}
	return nil
}

// walk checks every "image" key and every URL-like string below n. With
// generated set, it also checks embedded Compose files against the source
// and refuses Compose keys outside them.
func walk(n *yaml.Node, cfg *config, found map[string]bool, generated bool, visited map[*yaml.Node]bool) error {
	if n == nil || visited[n] {
		return nil
	}
	visited[n] = true
	switch n.Kind {
	case yaml.AliasNode:
		return walk(n.Alias, cfg, found, generated, visited)
	case yaml.ScalarNode:
		if urlLike(n.Value) && !allowedURL(n.Value, cfg) {
			return fmt.Errorf("line %d: URL %q is neither below %s/ nor in the source", n.Line, n.Value, cfg.baseURL)
		}
	case yaml.MappingNode:
		if generated && hasKey(n, "services") {
			var v any
			if err := n.Decode(&v); err != nil {
				return fmt.Errorf("line %d: %w", n.Line, err)
			}
			m, ok := v.(map[string]any)
			if !ok || !matchesCompose(m, cfg) {
				return fmt.Errorf("line %d: an embedded Compose file differs from every Compose file of the source", n.Line)
			}
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := resolve(n.Content[i])
			if key == nil || key.Kind != yaml.ScalarNode {
				continue
			}
			if key.Value == "image" {
				v := resolve(n.Content[i+1])
				if v == nil || v.Kind != yaml.ScalarNode || !cfg.images[v.Value] {
					return fmt.Errorf("line %d: image %q is not one of this release's images", n.Content[i+1].Line, value(v))
				}
				found[v.Value] = true
			}
		}
		if generated && hasKey(n, "services") {
			// Verified as a whole; its images and URLs are still checked.
			return walkChildren(n, cfg, found, false, visited)
		}
		if generated {
			for i := 0; i+1 < len(n.Content); i += 2 {
				if key := resolve(n.Content[i]); key != nil && key.Kind == yaml.ScalarNode && composeKeys[key.Value] {
					return fmt.Errorf("line %d: key %q is only allowed in a Compose file that matches the source", key.Line, key.Value)
				}
			}
		}
	}
	return walkChildren(n, cfg, found, generated, visited)
}

func walkChildren(n *yaml.Node, cfg *config, found map[string]bool, generated bool, visited map[*yaml.Node]bool) error {
	for _, c := range n.Content {
		if err := walk(c, cfg, found, generated, visited); err != nil {
			return err
		}
	}
	return nil
}

func hasKey(n *yaml.Node, k string) bool {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if key := resolve(n.Content[i]); key != nil && key.Kind == yaml.ScalarNode && key.Value == k {
			return true
		}
	}
	return false
}

func urlLike(s string) bool {
	l := strings.ToLower(strings.TrimSpace(s))
	return strings.Contains(l, "://") || strings.HasPrefix(l, "javascript:") || strings.HasPrefix(l, "data:") ||
		strings.HasPrefix(l, "vbscript:") || strings.HasPrefix(l, "file:")
}

func allowedURL(s string, cfg *config) bool {
	if cfg.strings[s] {
		return true
	}
	rest, ok := strings.CutPrefix(s, cfg.baseURL+"/")
	return ok && !strings.Contains(rest, "..") && !strings.ContainsAny(rest, "\\@ \t\r\n")
}

// matchesCompose compares the keys that decide what Compose runs.
func matchesCompose(m map[string]any, cfg *config) bool {
	c := canonicalCompose(m)
	for _, s := range cfg.composes {
		if reflect.DeepEqual(c, s) {
			return true
		}
	}
	return false
}

func canonicalCompose(m map[string]any) map[string]any {
	c := map[string]any{}
	for _, k := range composeTop {
		if v, ok := m[k]; ok {
			c[k] = v
		}
	}
	if s, ok := c["services"].(map[string]any); ok {
		c["services"] = stripServices(s)
	}
	return c
}

// stripAll removes the service-level x-casaos blocks of every Compose
// document (copies; the input is not changed).
func stripAll(docs []any) []any {
	out := make([]any, len(docs))
	for i, d := range docs {
		m, ok := d.(map[string]any)
		if !ok {
			out[i] = d
			continue
		}
		cp := make(map[string]any, len(m))
		for k, v := range m {
			cp[k] = v
		}
		if s, ok := cp["services"].(map[string]any); ok {
			cp["services"] = stripServices(s)
		}
		out[i] = cp
	}
	return out
}

func stripServices(s map[string]any) map[string]any {
	out := make(map[string]any, len(s))
	for name, svc := range s {
		sm, ok := svc.(map[string]any)
		if !ok {
			out[name] = svc
			continue
		}
		cp := make(map[string]any, len(sm))
		for k, v := range sm {
			if k != "x-casaos" {
				cp[k] = v
			}
		}
		out[name] = cp
	}
	return out
}

func collectStrings(n *yaml.Node, out map[string]bool, visited map[*yaml.Node]bool) {
	if n == nil || visited[n] {
		return
	}
	visited[n] = true
	if n.Kind == yaml.ScalarNode {
		out[n.Value] = true
	}
	if n.Kind == yaml.AliasNode {
		collectStrings(n.Alias, out, visited)
	}
	for _, c := range n.Content {
		collectStrings(c, out, visited)
	}
}

// resolve follows aliases (a bounded number of times).
func resolve(n *yaml.Node) *yaml.Node {
	for i := 0; n != nil && n.Kind == yaml.AliasNode && i < 32; i++ {
		n = n.Alias
	}
	if n != nil && n.Kind == yaml.AliasNode {
		return nil
	}
	return n
}

func value(n *yaml.Node) string {
	if n == nil {
		return "<alias>"
	}
	if n.Kind != yaml.ScalarNode {
		return "<not a string>"
	}
	return n.Value
}
