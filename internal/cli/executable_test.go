package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestExecutableSmokeTXTAR exercises a minimal set of compiled-binary E2E
// smoke scenarios (build-time DefaultFile, piped stdin detection, capture file
// permissions, and external EDITOR subprocess execution + filesystem effects).
func TestExecutableSmokeTXTAR(t *testing.T) {
	binDir := t.TempDir()
	binary := filepath.Join(binDir, "vifstab")
	build := exec.Command("go", "build", "-ldflags=-X github.com/arran4/vifstab.DefaultFile=fstab", "-o", binary, "../../cmd/vifstab")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	probe := filepath.Join(binDir, "editor-probe")
	build = exec.Command("go", "build", "-o", probe, "./testdata/editor")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build probe: %v\n%s", err, out)
	}
	for _, name := range []string{"systemctl", "sudo", "su", "doas", "pkexec", "run0", "mount", "umount", "lsblk", "blkid", "udevadm", "fdisk", "efibootmgr", "bootctl", "sh", "bash"} {
		if err := os.Symlink(probe, filepath.Join(binDir, name)); err != nil {
			t.Fatal(err)
		}
	}

	fixtures, err := filepath.Glob("testdata/smoke/*.txtar")
	if err != nil || len(fixtures) == 0 {
		t.Fatalf("smoke fixtures: %v", err)
	}
	for _, fixturePath := range fixtures {
		t.Run(filepath.Base(fixturePath), func(t *testing.T) {
			raw, err := os.ReadFile(fixturePath)
			if err != nil {
				t.Fatal(err)
			}
			fx, err := parseCLIFixture(raw)
			if err != nil {
				t.Fatalf("parse fixture: %v", err)
			}

			dir := t.TempDir()
			fstab := filepath.Join(dir, "fstab")
			if fx.HasFstab {
				if err := os.WriteFile(fstab, fx.Fstab, 0640); err != nil {
					t.Fatal(err)
				}
			}
			var before os.FileInfo
			if fx.HasFstab {
				before, err = os.Stat(fstab)
				if err != nil {
					t.Fatal(err)
				}
			}

			marker := filepath.Join(dir, "launched.json")
			command := exec.Command(binary, fx.Args...)
			command.Dir = dir
			command.Stdin = bytes.NewReader(fx.Stdin)
			env := []string{
				"PATH=" + binDir,
				"HOME=",
				"XDG_CACHE_HOME=",
				"USER=fixture",
				"VISUAL=" + probe,
				"EDITOR=" + probe,
				"TMPDIR=" + dir,
				"VIFSTAB_PROBE=" + marker,
				"VIFSTAB_EDITOR_EXIT=" + fx.EditorExit,
			}
			if fx.HasEditorWrite {
				env = append(env, "VIFSTAB_EDITOR_WRITE="+string(fx.EditorWrite))
			} else if len(fx.EditorAppend) > 0 {
				env = append(env, "VIFSTAB_EDITOR_APPEND="+string(fx.EditorAppend))
			}
			command.Env = env

			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			status := 0
			if err := command.Run(); err != nil {
				var exit *exec.ExitError
				if !errors.As(err, &exit) {
					t.Fatal(err)
				}
				status = exit.ExitCode()
			}
			if status != fx.Status || !bytes.Equal(stdout.Bytes(), fx.Stdout) || !bytes.Equal(stderr.Bytes(), fx.Stderr) {
				t.Fatalf("status %d want %d\nstdout: %q\nwant: %q\nstderr: %q\nwant: %q",
					status, fx.Status, stdout.String(), string(fx.Stdout), stderr.String(), string(fx.Stderr))
			}

			if fx.Editor {
				data, err := os.ReadFile(marker)
				if err != nil {
					t.Fatalf("editor did not launch: %v", err)
				}
				var child struct {
					UID, GID int
					Args     []string
				}
				if err := json.Unmarshal(data, &child); err != nil {
					t.Fatal(err)
				}
				if child.UID != os.Geteuid() || child.GID != os.Getegid() || len(child.Args) != 2 || child.Args[0] != "--" || !strings.HasPrefix(child.Args[1], dir+"/vifstab-") {
					t.Fatalf("unexpected editor credentials or arguments: %+v", child)
				}
				// Verify no editor temp files leaked in TMPDIR.
				if leftover, err := filepath.Glob(filepath.Join(dir, "vifstab-*")); err != nil || len(leftover) != 0 {
					t.Fatalf("editor temp files leaked: %v (err=%v)", leftover, err)
				}
			} else {
				if _, err := os.Stat(marker); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("unexpected subprocess: %v", err)
				}
				if fx.HasFstab && !fx.HasExpected {
					after, err := os.Stat(fstab)
					if err != nil {
						t.Fatal(err)
					}
					content, err := os.ReadFile(fstab)
					if err != nil {
						t.Fatal(err)
					}
					if !os.SameFile(before, after) || before.Mode() != after.Mode() || !before.ModTime().Equal(after.ModTime()) || !bytes.Equal(content, fx.Fstab) {
						t.Fatal("read-only route modified fstab")
					}
				}
			}

			if fx.HasExpected {
				content, err := os.ReadFile(fstab)
				if err != nil {
					t.Fatalf("read expected fstab: %v", err)
				}
				if !bytes.Equal(content, fx.ExpectedFstab) {
					t.Fatalf("fstab content = %q, want %q", string(content), string(fx.ExpectedFstab))
				}
			}
			if fx.HasExpectedMod {
				info, err := os.Stat(fstab)
				if err != nil {
					t.Fatal(err)
				}
				if uint32(info.Mode().Perm()) != fx.ExpectedMode {
					t.Fatalf("fstab mode = %04o, want %04o", info.Mode().Perm(), fx.ExpectedMode)
				}
			}
			archivePath := filepath.Join(dir, "backup", "fstab,v")
			switch fx.BackupExpect {
			case "present":
				if _, err := os.Stat(archivePath); err != nil {
					t.Fatalf("expected RCS archive at %s: %v", archivePath, err)
				}
			case "absent":
				if _, err := os.Stat(archivePath); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("expected absent RCS archive at %s, got err=%v", archivePath, err)
				}
			}
			if fx.HasCapture {
				archive, err := os.ReadFile(filepath.Join(dir, "case.txtar"))
				if err != nil || !bytes.Equal(archive, fx.Capture) {
					t.Fatalf("capture artifact mismatch: %v\ngot %q\nwant %q", err, string(archive), string(fx.Capture))
				}
				info, err := os.Stat(filepath.Join(dir, "case.txtar"))
				if err != nil || info.Mode().Perm() != 0600 {
					t.Fatalf("capture permissions: %v, %v", info, err)
				}
			}
		})
	}
}
