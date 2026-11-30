package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModuleSources(t *testing.T) {
	got, err := moduleSources([]byte("{\"Main\":true}\n{\"Path\":\"example.org/mod\",\"Dir\":\"/fixture/mod\"}"))
	if err != nil || len(got) != 1 || got[0].name != "example.org/mod" {
		t.Fatalf("module sources = %v, %v", got, err)
	}
	if _, err := moduleSources([]byte("{\"Path\":\"example.org/mod\"}")); err == nil {
		t.Fatal("missing module directory accepted")
	}
}

func TestRender(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{"NOTICE": "notice\n", "LICENSE": "license\n", "README.md": "not a notice"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	sources := []source{{"module", dir, true}}
	first, err := render(sources)
	if err != nil {
		t.Fatal(err)
	}
	second, err := render(sources)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatalf("non-deterministic rendering: %v", err)
	}
	if !strings.Contains(string(first), "LICENSE\n\nlicense\n\nNOTICE\n\nnotice") || strings.Contains(string(first), "not a notice") {
		t.Fatalf("unexpected notices: %s", first)
	}
	if _, err := render([]source{{"missing", t.TempDir(), true}}); err == nil {
		t.Fatal("missing license accepted")
	}
}
