package webui

import (
	"io/fs"
	"testing"
)

func TestFSHasIndex(t *testing.T) {
	b, err := fs.ReadFile(FS(), "index.html")
	if err != nil {
		t.Fatalf("index.html: %v", err)
	}
	if len(b) == 0 {
		t.Fatal("index.html is empty")
	}
}
