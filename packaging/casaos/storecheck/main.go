// Command storecheck checks the CasaOS / ZimaOS app store archive that
// .github/workflows/nas.yml builds with a third-party action, before the
// release workflow attaches it, and again before the site serves it.
//
//	go run ./packaging/casaos/storecheck -version X.Y.Z -source DIR \
//	    -base-url https://tsix2019.github.io/omniviewplus/casaos casaos-store.tar.gz
//
// DIR is a copy of packaging/casaos from the release's commit after
// "set-version.sh X.Y.Z DIR": the pinned app files. Only the app files are
// read and trusted: Apps/<App>/docker-compose.yml, Apps/<App>/*.png,
// store-config.json and supported-languages.json (see trusted). Everything
// else in DIR, such as storecheck's own code and test data, README.md and
// set-version.sh, is ignored. The store must do what those files do and
// nothing else:
//
//   - The archive holds only regular files and directories, all below
//     casaos/, with clean relative names and no duplicates, and a non-empty
//     casaos/store.json. Nothing is unpacked to disk.
//   - Every .yml or .yaml file must be at the path of a YAML file of DIR
//     (casaos/<path in DIR>) and equal that file, compared as parsed YAML
//     (so re-serialising is fine): either in full, or with the
//     service-level x-casaos blocks removed (the v2 store build strips
//     them; Compose ignores them). Changing them is not allowed.
//   - Every .png must be at the path of a PNG of DIR, be a PNG (magic
//     bytes) and be byte-identical to it. No other picture type (no SVG).
//   - In a .json file, a mapping with a key that is "services" under case folding (an
//     embedded Compose file) must be spelled "services" and equal one of
//     DIR's Compose documents in full (app-level x-casaos included), or
//     with the service-level x-casaos removed.
//   - In a .json file, an "x-casaos" mapping must equal an app-level or service-level
//     x-casaos block of DIR.
//   - Elsewhere in a .json file, keys that change what a container does (build,
//     privileged, entrypoint, command, volumes, ...) are refused under any
//     spelling, and the keys CasaOS uses to open or set up an app
//     (hostname, scheme, index, port_map and every *-cmd key) must have a
//     value of DIR's app-level x-casaos for that key.
//   - In every JSON and YAML file: no two keys of a mapping may differ only
//     by case; only the YAML core tags are allowed (no !reset, !override or
//     other local tags, which Compose acts on and the comparison would
//     not see); every "image" key (any quoting, escapes, aliases, merge
//     keys; "Image" and other spellings are refused) must name
//     ghcr.io/tsix2019/omniviewplus-hub:X.Y.Z or
//     ghcr.io/tsix2019/omniviewplus-agent:X.Y.Z, and at least one image must
//     appear; every URL-like string (with "://", starting with "//", or with
//     a javascript:, data:, vbscript: or file: scheme) must appear verbatim
//     in DIR's files, or start with the base URL and a slash and, after
//     percent-decoding, have no dot segments, backslashes, "@" or
//     whitespace.
//
// The verbatim rule trusts DIR's own strings. Should DIR ever hold a
// CasaOS variable (such as $AppID) inside a URL, that string would be
// allowed as is and expand at install time.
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
	"net/url"
	"os"
	"path"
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
	// JSON file they may appear (under any spelling) only inside an
	// embedded Compose file that matches the source. ports and environment
	// are left out: the CasaOS metadata uses those names for descriptions,
	// and they do nothing outside a Compose file.
	composeKeys = map[string]bool{
		"build": true, "privileged": true, "entrypoint": true, "command": true,
		"volumes": true, "volumes_from": true, "devices": true, "cap_add": true,
		"security_opt": true, "pid": true, "ipc": true, "network_mode": true,
		"userns_mode": true, "user": true, "driver_opts": true, "extends": true,
		"include": true, "configs": true, "secrets": true,
		"env_file": true, "cgroup": true, "services": true,
	}
	// App-level x-casaos keys CasaOS uses to open or set up an app; outside
	// a matched block they must carry a value of the source's block.
	appKeys = map[string]bool{"hostname": true, "scheme": true, "index": true, "port_map": true}
	// The tags yaml.v3 resolves for plain YAML and JSON.
	coreTags = map[string]bool{
		"": true, "!!str": true, "!!int": true, "!!float": true, "!!bool": true,
		"!!null": true, "!!map": true, "!!seq": true, "!!merge": true, "!!timestamp": true,
	}
)

// srcYAML is one YAML file of the source: its documents in full and with
// the service-level x-casaos removed.
type srcYAML struct{ full, stripped []any }

// config is what an archive is checked against.
type config struct {
	images  map[string]bool
	baseURL string
	yamls   map[string]srcYAML  // by path in the source
	pngs    map[string][32]byte // by path in the source
	compose []any               // Compose documents, full and stripped
	xcasaos []any               // app-level and service-level x-casaos blocks
	appVals map[string][]any    // app-level x-casaos values by key
	strings map[string]bool     // every scalar of the source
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

// trustedTop are the store files at the root of the source that loadSource
// reads besides the apps.
var trustedTop = map[string]bool{"store-config.json": true, "supported-languages.json": true}

// trusted reports whether loadSource reads the source file p: one of
// trustedTop, or directly in an app directory Apps/<App>/ the Compose file
// docker-compose.yml or a .png (names compared exactly, so compose.YML or
// icon.PNG is not trusted). A store file at another path then has no
// source file to match, and storecheck refuses it.
func trusted(p string) bool {
	if trustedTop[p] {
		return true
	}
	parts := strings.Split(p, "/")
	if len(parts) != 3 || parts[0] != "Apps" || parts[1] == "" {
		return false
	}
	return parts[2] == "docker-compose.yml" || (len(parts[2]) > len(".png") && strings.HasSuffix(parts[2], ".png"))
}

// loadSource reads the pinned app files below the root of fsys, the files
// for which trusted is true, and ignores every other file.
func loadSource(fsys fs.FS, version, baseURL string) (*config, error) {
	cfg := &config{
		images: map[string]bool{
			"ghcr.io/tsix2019/omniviewplus-hub:" + version:   true,
			"ghcr.io/tsix2019/omniviewplus-agent:" + version: true,
		},
		baseURL: baseURL,
		yamls:   map[string]srcYAML{},
		pngs:    map[string][32]byte{},
		appVals: map[string][]any{},
		strings: map[string]bool{},
	}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !trusted(p) {
			return nil
		}
		ext := path.Ext(p)
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		if ext == ".png" {
			cfg.pngs[p] = sha256.Sum256(b)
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
			m, ok := v.(map[string]any)
			if !ok {
				continue
			}
			if _, ok := m["services"]; ok {
				cfg.compose = append(cfg.compose, m, stripDoc(m))
				if s, ok := m["services"].(map[string]any); ok {
					for _, svc := range s {
						if sm, ok := svc.(map[string]any); ok {
							if x, ok := sm["x-casaos"]; ok {
								cfg.xcasaos = append(cfg.xcasaos, x)
							}
						}
					}
				}
			}
			if x, ok := m["x-casaos"].(map[string]any); ok {
				cfg.xcasaos = append(cfg.xcasaos, x)
				for k, v := range x {
					cfg.appVals[strings.ToLower(k)] = append(cfg.appVals[strings.ToLower(k)], v)
				}
			}
		}
		if ext != ".json" {
			stripped := make([]any, len(docs))
			for i, d := range docs {
				stripped[i] = stripDoc(d)
			}
			cfg.yamls[p] = srcYAML{full: docs, stripped: stripped}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(cfg.compose) == 0 || len(cfg.pngs) == 0 {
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
		rel := strings.TrimPrefix(name, "casaos/")
		var ferr error
		switch strings.ToLower(path.Ext(name)) {
		case ".yml", ".yaml":
			ferr = checkYAML(rel, b, cfg, found)
		case ".json":
			ferr = checkJSON(b, cfg, found)
		case ".png":
			want, ok := cfg.pngs[rel]
			switch {
			case !ok:
				ferr = errors.New("the source has no PNG at this path")
			case !bytes.HasPrefix(b, pngMagic):
				ferr = errors.New("not a PNG")
			case sha256.Sum256(b) != want:
				ferr = errors.New("differs from the source's PNG at this path")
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

// checkYAML requires the file to equal the source's YAML file at the same
// path, in full or with the service-level x-casaos removed.
func checkYAML(rel string, b []byte, cfg *config, found map[string]bool) error {
	src, ok := cfg.yamls[rel]
	if !ok {
		return errors.New("the source has no YAML file at this path")
	}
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
	if reflect.DeepEqual(docs, src.full) || reflect.DeepEqual(docs, src.stripped) {
		return nil
	}
	return errors.New("differs from the source's file at this path (only the release version may differ, and the service-level x-casaos may be removed)")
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

// walk checks tags, keys, every "image" key and every URL-like string below
// n. With generated set (JSON), it also checks embedded Compose files and
// x-casaos blocks against the source and refuses Compose keys and changed
// app settings elsewhere.
func walk(n *yaml.Node, cfg *config, found map[string]bool, generated bool, visited map[*yaml.Node]bool) error {
	if n == nil || visited[n] {
		return nil
	}
	visited[n] = true
	if !coreTags[n.Tag] {
		return fmt.Errorf("line %d: tag %s is not allowed", n.Line, n.Tag)
	}
	switch n.Kind {
	case yaml.AliasNode:
		return walk(n.Alias, cfg, found, generated, visited)
	case yaml.ScalarNode:
		if urlLike(n.Value) && !allowedURL(n.Value, cfg) {
			return fmt.Errorf("line %d: URL %q is neither below %s/ nor in the source", n.Line, n.Value, cfg.baseURL)
		}
	case yaml.MappingNode:
		folded := map[string]string{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := resolve(n.Content[i])
			if key == nil || key.Kind != yaml.ScalarNode {
				continue
			}
			f := strings.ToLower(key.Value)
			if prev, ok := folded[f]; ok {
				return fmt.Errorf("line %d: keys %q and %q differ only by case (or repeat)", key.Line, prev, key.Value)
			}
			folded[f] = key.Value
		}
		if generated {
			if k, ok := folded["services"]; ok {
				if k != "services" {
					return fmt.Errorf("line %d: key %q", n.Line, k)
				}
				var v any
				if err := n.Decode(&v); err != nil {
					return fmt.Errorf("line %d: %w", n.Line, err)
				}
				if !anyEqual(v, cfg.compose) {
					return fmt.Errorf("line %d: an embedded Compose file differs from every Compose file of the source", n.Line)
				}
				// Verified as a whole; tags, images and URLs are still checked.
				return walkChildren(n, cfg, found, false, visited)
			}
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := resolve(n.Content[i])
			if key == nil || key.Kind != yaml.ScalarNode {
				continue
			}
			val := n.Content[i+1]
			f := strings.ToLower(key.Value)
			if f == "image" {
				if key.Value != "image" {
					return fmt.Errorf("line %d: key %q", key.Line, key.Value)
				}
				v := resolve(val)
				if v == nil || v.Kind != yaml.ScalarNode || !cfg.images[v.Value] {
					return fmt.Errorf("line %d: image %q is not one of this release's images", val.Line, value(v))
				}
				found[v.Value] = true
				continue
			}
			if !generated {
				continue
			}
			switch {
			case composeKeys[f]:
				return fmt.Errorf("line %d: key %q is only allowed in a Compose file that matches the source", key.Line, key.Value)
			case f == "x-casaos":
				var v any
				if key.Value != "x-casaos" || val.Decode(&v) != nil || !anyEqual(v, cfg.xcasaos) {
					return fmt.Errorf("line %d: an x-casaos block differs from every x-casaos block of the source", key.Line)
				}
				if err := walk(val, cfg, found, false, visited); err != nil {
					return err
				}
			case appKeys[f] || strings.HasSuffix(f, "-cmd"):
				var v any
				if val.Decode(&v) != nil || !anyEqual(v, cfg.appVals[f]) {
					return fmt.Errorf("line %d: %q is not the source's app setting", key.Line, key.Value)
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

func anyEqual(v any, set []any) bool {
	for _, s := range set {
		if reflect.DeepEqual(v, s) {
			return true
		}
	}
	return false
}

func urlLike(s string) bool {
	l := strings.ToLower(strings.TrimSpace(s))
	return strings.Contains(l, "://") || strings.HasPrefix(l, "//") || strings.HasPrefix(l, `\\`) ||
		strings.HasPrefix(l, "javascript:") || strings.HasPrefix(l, "data:") ||
		strings.HasPrefix(l, "vbscript:") || strings.HasPrefix(l, "file:")
}

// allowedURL accepts a string of the source, or a URL below the base URL
// that stays below it after percent-decoding and dot-segment removal.
func allowedURL(s string, cfg *config) bool {
	if cfg.strings[s] {
		return true
	}
	rest, ok := strings.CutPrefix(s, cfg.baseURL+"/")
	if !ok {
		return false
	}
	dec, err := url.PathUnescape(rest)
	if err != nil || strings.ContainsAny(dec, "\\@ \t\r\n\x00") {
		return false
	}
	p := dec
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if p == "" {
		return true
	}
	return path.Clean("/"+p) == "/"+strings.TrimSuffix(p, "/") && !strings.Contains(p, "//")
}

// stripDoc returns a copy of a Compose document without the service-level
// x-casaos blocks (other documents unchanged).
func stripDoc(d any) any {
	m, ok := d.(map[string]any)
	if !ok {
		return d
	}
	s, ok := m["services"].(map[string]any)
	if !ok {
		return d
	}
	cp := make(map[string]any, len(m))
	for k, v := range m {
		cp[k] = v
	}
	out := make(map[string]any, len(s))
	for name, svc := range s {
		sm, ok := svc.(map[string]any)
		if !ok {
			out[name] = svc
			continue
		}
		c := make(map[string]any, len(sm))
		for k, v := range sm {
			if k != "x-casaos" {
				c[k] = v
			}
		}
		out[name] = c
	}
	cp["services"] = out
	return cp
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
