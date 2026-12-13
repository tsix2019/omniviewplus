// Command storecheck checks the CasaOS / ZimaOS app store archive that
// .github/workflows/nas.yml builds with a third-party action, before the
// release workflow attaches it and the site serves it.
//
//	go run ./packaging/casaos/storecheck -version X.Y.Z casaos-store.tar.gz
//
// The archive must hold only regular files and directories, all below
// casaos/, with clean relative names and no duplicates, and casaos/store.json.
// Every .json, .yml and .yaml file must parse (JSON is read as YAML, so
// escapes such as \u0061 are decoded), and every mapping key "image" in it,
// in any quoting style, through aliases and merge keys too, must have the
// value ghcr.io/tsix2019/omniviewplus-hub:X.Y.Z or
// ghcr.io/tsix2019/omniviewplus-agent:X.Y.Z; at least one image must appear.
// Other files may only be pictures (by extension). Nothing is unpacked to
// disk. It prints the images it found, or the first problem and exits 1.
package main

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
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
	versionRE   = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	pictureExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".svg": true, ".ico": true}
)

func main() {
	version := flag.String("version", "", "release version x.y.z")
	flag.Parse()
	if flag.NArg() != 1 || !versionRE.MatchString(*version) {
		fmt.Fprintln(os.Stderr, "usage: storecheck -version X.Y.Z casaos-store.tar.gz")
		os.Exit(2)
	}
	f, err := os.Open(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "storecheck:", err)
		os.Exit(1)
	}
	defer f.Close()
	images, err := check(f, *version)
	if err != nil {
		fmt.Fprintln(os.Stderr, "storecheck:", err)
		os.Exit(1)
	}
	fmt.Println("storecheck: images:", strings.Join(images, " "))
}

// check reads the gzip-compressed tar archive r and returns the sorted,
// distinct images it names.
func check(r io.Reader, version string) ([]string, error) {
	allowed := map[string]bool{
		"ghcr.io/tsix2019/omniviewplus-hub:" + version:   true,
		"ghcr.io/tsix2019/omniviewplus-agent:" + version: true,
	}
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
		ext := strings.ToLower(path.Ext(name))
		switch {
		case ext == ".json" || ext == ".yml" || ext == ".yaml":
			if err := checkDocument(b, allowed, found); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
		case pictureExts[ext]:
		default:
			return nil, fmt.Errorf("%s: unexpected file type (only .json, .yml, .yaml and pictures)", name)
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

// checkDocument parses every YAML (or JSON) document in b and checks every
// "image" key.
func checkDocument(b []byte, allowed, found map[string]bool) error {
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	for {
		var doc yaml.Node
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("does not parse: %w", err)
		}
		if err := walk(&doc, allowed, found, map[*yaml.Node]bool{}); err != nil {
			return err
		}
	}
}

func walk(n *yaml.Node, allowed, found map[string]bool, visited map[*yaml.Node]bool) error {
	if n == nil || visited[n] {
		return nil
	}
	visited[n] = true
	if n.Kind == yaml.AliasNode {
		return walk(n.Alias, allowed, found, visited)
	}
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := resolve(n.Content[i])
			if key != nil && key.Kind == yaml.ScalarNode && key.Value == "image" {
				v := resolve(n.Content[i+1])
				if v == nil || v.Kind != yaml.ScalarNode || !allowed[v.Value] {
					return fmt.Errorf("line %d: image %q is not one of this release's images", n.Content[i+1].Line, value(v))
				}
				found[v.Value] = true
			}
		}
	}
	for _, c := range n.Content {
		if err := walk(c, allowed, found, visited); err != nil {
			return err
		}
	}
	return nil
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
