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
	for _, tool := range []string{"ci", "co", "rlog", "rcs"} {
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
		got, err := os.ReadFile(live)
		if err != nil || !bytes.Equal(got, []byte(content)) {
			t.Fatalf("live save %d: got %q, want %q: %v", i+1, got, content, err)
		}
		assertGNUHistory(t, archive, revisions[:i+2])
	}
}

func assertGNUHistory(t *testing.T, archive string, revisions []string) {
	t.Helper()
	log, err := exec.Command("rlog", archive).CombinedOutput()
	if err != nil {
		t.Fatalf("rlog: %v: %s", err, log)
	}
	count := 0
	for _, line := range strings.Split(string(log), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "revision" {
			count++
		}
	}
	if count != len(revisions) {
		t.Fatalf("rlog returned %d revisions, want %d: %s", count, len(revisions), log)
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

func TestGNUOracleAppendExistingArchive(t *testing.T) {
	for _, tool := range []string{"ci", "co", "rlog", "rcs"} {
		if _, err := exec.LookPath(tool); err != nil {
			if os.Getenv("RCS_ORACLE_REQUIRED") == "1" {
				t.Fatalf("required GNU RCS tool %s: %v", tool, err)
			}
			t.Skipf("GNU RCS tool %s unavailable", tool)
		}
	}
	root := t.TempDir()
	dir := filepath.Join(root, "RCS")
	live := filepath.Join(root, "fstab")
	archive := filepath.Join(dir, "fstab,v")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	original, edited := "# GNU original\n", "# vifstab changed\n"
	if err := os.WriteFile(live, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(tool string, args ...string) {
		t.Helper()
		cmd := exec.Command(tool, args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v: %v: %s", tool, args, err, out)
		}
	}
	run("ci", "-q", "-i", "-u", "-t-", "-minitial", "fstab")
	// This case tests reuse of native archives, not the policy for foreign
	// logical locks. Use GNU's non-strict mode explicitly.
	run("rcs", "-q", "-U", archive)
	assertGNUHistory(t, archive, []string{original})
	result := SaveAndVersion(config.Config{FilePath: live, BackupDir: dir}, []byte(edited), DefaultFS)
	if result.Err != nil || !result.Saved || !result.Versioned {
		t.Fatalf("append to GNU archive: %+v", result)
	}
	assertGNUHistory(t, archive, []string{original, edited})
}
