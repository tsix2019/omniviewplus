package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"strings"
	"testing"
)

type entry struct {
	name string
	typ  byte
	body string
	link string
}

func archive(t *testing.T, entries ...entry) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, e := range entries {
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		h := &tar.Header{Name: e.name, Typeflag: typ, Mode: 0o644, Linkname: e.link}
		if typ == tar.TypeReg {
			h.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf
}

const (
	hub   = "ghcr.io/tsix2019/omniviewplus-hub:0.5.0"
	agent = "ghcr.io/tsix2019/omniviewplus-agent:0.5.0"
)

func good(extra ...entry) []entry {
	return append([]entry{
		{name: "casaos/", typ: tar.TypeDir},
		{name: "casaos/store.json", body: `{"apps":{"hub":{"image":"` + hub + `"}}}`},
		{name: "casaos/Apps/OmniViewPlusAgent/docker-compose.yml", body: "services:\n  agent:\n    image: " + agent + "\n"},
		{name: "casaos/Apps/OmniViewPlusAgent/icon.png", body: "\x89PNG image: evil"},
	}, extra...)
}

func TestGoodStore(t *testing.T) {
	images, err := check(archive(t, good()...), "0.5.0")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(images, " ") != agent+" "+hub {
		t.Fatalf("images = %v", images)
	}
}

func TestRefused(t *testing.T) {
	cases := map[string][]entry{
		// The reviewer's bypass of the grep check (re-review 1, R-M1).
		"single-quoted key": good(entry{name: "casaos/a/docker-compose.yml", body: "services:\n  evil:\n    'image': evil.example/backdoor:1\n"}),
		"json escape":       good(entry{name: "casaos/a.json", body: `{"a":{"im\u0061ge":"evil.example/x:1","image":"` + hub + `"}}`}),
		"double-quoted key": good(entry{name: "casaos/b.yaml", body: "\"image\" : evil:1\n"}),
		"flow style":        good(entry{name: "casaos/c.yml", body: "services: {hub: {image: evil/hub:1}}\n"}),
		"complex key":       good(entry{name: "casaos/d.yml", body: "services:\n  hub:\n    ? image\n    : evil:1\n"}),
		"alias value":       good(entry{name: "casaos/e.yml", body: "x: &x evil:1\nservices:\n  hub:\n    image: *x\n"}),
		"merge key":         good(entry{name: "casaos/f.yml", body: "base: &b {image: evil:1}\nservices:\n  hub:\n    <<: *b\n"}),
		"second document":   good(entry{name: "casaos/g.yml", body: "image: " + hub + "\n---\nimage: evil:1\n"}),
		"mapping value":     good(entry{name: "casaos/h.yml", body: "image: {name: evil}\n"}),
		"old version":       good(entry{name: "casaos/i.yml", body: "image: ghcr.io/tsix2019/omniviewplus-hub:0.4.0\n"}),
		"digest suffix":     good(entry{name: "casaos/j.yml", body: "image: " + hub + "@sha256:00\n"}),
		"does not parse":    good(entry{name: "casaos/k.yml", body: "a: [\n"}),
		"other file type":   good(entry{name: "casaos/l.txt", body: "image: evil"}),
		"symlink":           good(entry{name: "casaos/p", typ: tar.TypeSymlink, link: "/etc/passwd"}),
		"hard link":         good(entry{name: "casaos/q.png", typ: tar.TypeLink, link: "casaos/store.json"}),
		"outside casaos":    good(entry{name: "other/x.png", body: "x"}),
		"dot dot":           good(entry{name: "casaos/../x.png", body: "x"}),
		"absolute":          good(entry{name: "/casaos/x.png", body: "x"}),
		"dot prefix":        good(entry{name: "./casaos/x.png", body: "x"}),
		"backslash":         good(entry{name: "casaos\\x.png", body: "x"}),
		"duplicate":         good(entry{name: "casaos/store.json", body: "{}"}),
		"no store.json": {
			{name: "casaos/a.yml", body: "image: " + hub + "\n"},
		},
		"no image": {
			{name: "casaos/store.json", body: "{}"},
		},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			if images, err := check(archive(t, entries...), "0.5.0"); err == nil {
				t.Fatalf("accepted, images %v", images)
			} else {
				t.Log(err)
			}
		})
	}
}

func TestNotAnArchive(t *testing.T) {
	if _, err := check(strings.NewReader("not gzip"), "0.5.0"); err == nil {
		t.Fatal("accepted")
	}
}
