package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/arran4/vifstab"
	"github.com/arran4/vifstab/internal/cli"
)

func TestManpageConciseRenderAndStructure(t *testing.T) {
	raw := string(vifstab.ManpageMarkdown)
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	if len(lines) > 160 {
		t.Fatalf("manpage.md should remain concise (got %d lines, want <= 160)", len(lines))
	}
	if !strings.HasPrefix(lines[0], "# vifstab(1)") {
		t.Fatalf("expected # vifstab(1) header matching --output vifstab.1, got %q", lines[0])
	}

	headings := regexp.MustCompile(`(?m)^## (.+)$`).FindAllStringSubmatch(raw, -1)
	if len(headings) == 0 {
		t.Fatal("no top-level sections found in manpage.md")
	}
	if got := headings[len(headings)-1][1]; got != "SEE ALSO" {
		t.Fatalf("SEE ALSO must be the final top-level section, got %q", got)
	}

	outPath := filepath.Join(t.TempDir(), "vifstab.1")
	if err := cli.Manpage(outPath); err != nil {
		t.Fatalf("cli.Manpage failed: %v", err)
	}
	rendered, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(rendered)
	for _, token := range []string{"vifstab", "verify", "edit", "format", "diagram", "uefi", "manpage", "version", "SEE ALSO"} {
		if !strings.Contains(text, token) {
			t.Fatalf("rendered manpage missing %q", token)
		}
	}
}
