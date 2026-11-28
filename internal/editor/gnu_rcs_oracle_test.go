package editor

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arran4/vifstab/internal/config"
)

func TestGNUOracleVersionedSave(t *testing.T) {
	for _, tool := range []string{"ci", "co", "rlog"} {
		if _, err := exec.LookPath(tool); err != nil {
			if os.Getenv("RCS_ORACLE_REQUIRED") == "1" {
				t.Fatalf("required GNU RCS tool %s: %v", tool, err)
			}
			t.Skipf("GNU RCS tool %s unavailable", tool)
		}
	}
	root := t.TempDir()
	live := filepath.Join(root, "fstab")
	dir := filepath.Join(root, "backup")
	archive := filepath.Join(dir, "fstab,v")
	t.Setenv("USER", "fixture")
	middle := strings.Repeat("# unchanged\n", 50)
	revisions := []string{"# original\n", "# literal @ $Id$\r\n", "# first\n"+middle+"# last", "# changed\n"+middle+"# end\n", ""}
	if err := os.WriteFile(live, []byte(revisions[0]), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{FilePath: live, BackupDir: dir}
	for i, content := range revisions[1:] {
		result := SaveAndVersion(cfg, []byte(content), DefaultFS)
		if result.Err != nil || !result.Saved || !result.Versioned {
			t.Fatalf("save %d: %+v", i+1, result)
		}
	}
	log, err := exec.Command("rlog", archive).CombinedOutput()
	if err != nil {
		t.Fatalf("rlog: %v: %s", err, log)
	}
	for i, want := range revisions {
		rev := fmt.Sprintf("1.%d", i+1)
		found := false
		for _, line := range strings.Split(string(log), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == "revision" && fields[1] == rev {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing revision %s", rev)
		}
		var stderr bytes.Buffer
		cmd := exec.Command("co", "-q", "-p"+rev, "-ko", archive)
		cmd.Stderr = &stderr
		got, err := cmd.Output()
		if err != nil || !bytes.Equal(got, []byte(want)) {
			t.Fatalf("GNU checkout %s: got %q, want %q: %v: %s", rev, got, want, err, stderr.String())
		}
	}
}
