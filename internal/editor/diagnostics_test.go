package editor

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arran4/vifstab/internal/config"
	"github.com/arran4/vifstab/internal/rcs"
)

func TestOperationalDiagnosticsInEditorAndRCS(t *testing.T) {
	t.Run("resolveTarget directory includes path and type", func(t *testing.T) {
		dir := t.TempDir()
		_, err := resolveTarget(dir, osFS{})
		if err == nil || !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), "regular file") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("VerifyAndLint missing file names open fstab file and path", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing.fstab")
		_, err := VerifyAndLint(config.Config{FilePath: missing}, &mockAPI{})
		if err == nil || !strings.Contains(err.Error(), "open fstab file") || !strings.Contains(err.Error(), missing) || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("EditAndLint validation prompt EOF wraps io.EOF cleanly", func(t *testing.T) {
		dest := filepath.Join(t.TempDir(), "fstab")
		if err := os.WriteFile(dest, []byte("# init\n"), 0640); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err := EditAndLint(config.Config{FilePath: dest}, &blockingWorkflowAPI{}, Dependencies{
			FS:     osFS{},
			Input:  strings.NewReader(""),
			Output: &out,
			Editor: func(path string) error {
				return os.WriteFile(path, []byte("/dev/missing /missing ext4 defaults 0\n"), 0600)
			},
		})
		if !errors.Is(err, io.EOF) || strings.Contains(err.Error(), "%!w") || !strings.Contains(err.Error(), dest) {
			t.Fatalf("unexpected EOF prompt error: %v", err)
		}
	})

	t.Run("rcs.Update missing dir failure includes backup dir path", func(t *testing.T) {
		parentFile := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(parentFile, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		err := rcs.Update("/etc/fstab", []byte("data"), rcs.Config{Dir: parentFile})
		if err == nil || !strings.Contains(err.Error(), parentFile) || !strings.Contains(err.Error(), "create rcs dir") {
			t.Fatalf("unexpected rcs error: %v", err)
		}
	})
}
