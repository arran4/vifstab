package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/arran4/vifstab"
	"github.com/arran4/vifstab/cmd"
	"github.com/arran4/vifstab/internal/editor"
	"github.com/arran4/vifstab/internal/rules"
	"github.com/arran4/vifstab/internal/uefi"
)

func runDirectCommandFixture(args []string, env runtimeEnv) (int, error) {
	if len(args) == 0 {
		return 1, fmt.Errorf("missing command name")
	}
	sub := args[0]
	rest := args[1:]
	seen := map[string]bool{}

	var err error
	switch sub {
	case "verify":
		file := vifstab.DefaultFile
		var snapshot, capture string
		var static, unredacted bool
		var operands []string
		for i := 0; i < len(rest); i++ {
			switch rest[i] {
			case "--file", "-file":
				i++
				if i >= len(rest) {
					return 1, fmt.Errorf("flag needs an argument: %s", rest[i-1])
				}
				file = rest[i]
				seen["file"] = true
			case "--snapshot", "-snapshot":
				i++
				if i >= len(rest) {
					return 1, fmt.Errorf("flag needs an argument: %s", rest[i-1])
				}
				snapshot = rest[i]
				seen["snapshot"] = true
			case "--capture", "-capture":
				i++
				if i >= len(rest) {
					return 1, fmt.Errorf("flag needs an argument: %s", rest[i-1])
				}
				capture = rest[i]
				seen["capture"] = true
			case "--static", "-static":
				static = true
				seen["static"] = true
			case "--unredacted", "-unredacted":
				unredacted = true
				seen["unredacted"] = true
			default:
				operands = append(operands, rest[i])
			}
		}
		err = verifyCmdWithEnv(file, snapshot, capture, static, unredacted, seen, env, operands...)
	case "format":
		file := vifstab.DefaultFile
		var backupDir string
		metadataPolicy := "strict"
		var inPlace bool
		var operands []string
		for i := 0; i < len(rest); i++ {
			switch rest[i] {
			case "--file", "-file":
				i++
				if i >= len(rest) {
					return 1, fmt.Errorf("flag needs an argument: %s", rest[i-1])
				}
				file = rest[i]
				seen["file"] = true
			case "--in-place", "-in-place", "-i":
				inPlace = true
				seen["in-place"] = true
			case "--backup-dir", "-backup-dir":
				i++
				if i >= len(rest) {
					return 1, fmt.Errorf("flag needs an argument: %s", rest[i-1])
				}
				backupDir = rest[i]
				seen["backup-dir"] = true
			case "--metadata-policy", "-metadata-policy":
				i++
				if i >= len(rest) {
					return 1, fmt.Errorf("flag needs an argument: %s", rest[i-1])
				}
				metadataPolicy = rest[i]
				seen["metadata-policy"] = true
			default:
				operands = append(operands, rest[i])
			}
		}
		err = formatCmdWithEnv(file, inPlace, backupDir, metadataPolicy, seen, env, operands...)
	case "edit":
		file := vifstab.DefaultFile
		var backupDir string
		systemdReload := "warn"
		metadataPolicy := "strict"
		var operands []string
		for i := 0; i < len(rest); i++ {
			switch rest[i] {
			case "--file", "-file":
				i++
				if i >= len(rest) {
					return 1, fmt.Errorf("flag needs an argument: %s", rest[i-1])
				}
				file = rest[i]
				seen["file"] = true
			case "--backup-dir", "-backup-dir":
				i++
				if i >= len(rest) {
					return 1, fmt.Errorf("flag needs an argument: %s", rest[i-1])
				}
				backupDir = rest[i]
				seen["backup-dir"] = true
			case "--systemd-reload", "-systemd-reload":
				i++
				if i >= len(rest) {
					return 1, fmt.Errorf("flag needs an argument: %s", rest[i-1])
				}
				systemdReload = rest[i]
				seen["systemd-reload"] = true
			case "--metadata-policy", "-metadata-policy":
				i++
				if i >= len(rest) {
					return 1, fmt.Errorf("flag needs an argument: %s", rest[i-1])
				}
				metadataPolicy = rest[i]
				seen["metadata-policy"] = true
			default:
				operands = append(operands, rest[i])
			}
		}
		err = editCmdWithEnv(file, backupDir, systemdReload, metadataPolicy, seen, env, operands...)
	default:
		return 1, fmt.Errorf("unsupported direct command fixture %q", sub)
	}

	if err == nil {
		return 0, nil
	}
	var exitCode *cmd.ErrExitCode
	if errors.As(err, &exitCode) {
		if exitCode.Err != nil {
			fmt.Fprintf(env.stderr, "Error: %v\n", exitCode.Err)
		}
		return exitCode.Code, nil
	}
	if errors.Is(err, cmd.ErrUsage) {
		fmt.Fprintf(env.stderr, "Error: %v\n", err)
		return 1, nil
	}
	fmt.Fprintf(env.stderr, "Error: %s failed: %v\n", sub, err)
	return 1, nil
}

func TestDirectCommandsTXTAR(t *testing.T) {
	fixtures, err := filepath.Glob("testdata/commands/*.txtar")
	if err != nil || len(fixtures) == 0 {
		t.Fatalf("command fixtures: %v", err)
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
			t.Chdir(dir)
			origDefault := vifstab.DefaultFile
			vifstab.DefaultFile = "fstab"
			defer func() { vifstab.DefaultFile = origDefault }()

			fstab := filepath.Join(dir, "fstab")
			var before os.FileInfo
			if fx.HasFstab {
				if err := os.WriteFile(fstab, fx.Fstab, 0640); err != nil {
					t.Fatal(err)
				}
				before, err = os.Stat(fstab)
				if err != nil {
					t.Fatal(err)
				}
			}

			var stdout, stderr bytes.Buffer
			env := runtimeEnv{
				stdin:      bytes.NewReader(fx.Stdin),
				stdout:     &stdout,
				stderr:     &stderr,
				api:        rules.StaticAPI{},
				editorDeps: editor.DefaultDependencies(),
				pipedSet:   true,
				stdinPiped: len(fx.Stdin) > 0,
			}

			status, harnessErr := runDirectCommandFixture(fx.Args, env)
			if harnessErr != nil {
				t.Fatalf("harness error: %v", harnessErr)
			}
			if status != fx.Status || !bytes.Equal(stdout.Bytes(), fx.Stdout) || !bytes.Equal(stderr.Bytes(), fx.Stderr) {
				t.Fatalf("status %d want %d\nstdout: %q\nwant: %q\nstderr: %q\nwant: %q",
					status, fx.Status, stdout.String(), string(fx.Stdout), stderr.String(), string(fx.Stderr))
			}
			if fx.HasFstab {
				after, err := os.Stat(fstab)
				if err != nil {
					t.Fatal(err)
				}
				content, err := os.ReadFile(fstab)
				if err != nil {
					t.Fatal(err)
				}
				if !os.SameFile(before, after) || before.Mode() != after.Mode() || !bytes.Equal(content, fx.Fstab) {
					t.Fatal("read-only direct command modified fstab")
				}
			}
			if fx.HasCapture {
				gotCapture, err := os.ReadFile(filepath.Join(dir, "case.txtar"))
				if err != nil || !bytes.Equal(gotCapture, fx.Capture) {
					t.Fatalf("capture artifact mismatch: err=%v\ngot:\n%s\nwant:\n%s", err, gotCapture, fx.Capture)
				}
				info, err := os.Stat(filepath.Join(dir, "case.txtar"))
				if err != nil || info.Mode().Perm() != 0600 {
					t.Fatalf("capture permissions: %v, %v", info, err)
				}
			}
		})
	}
}

type fakeEFIProvider struct{}

func (fakeEFIProvider) Stat(path string) (os.FileInfo, error) {
	if path == "/sys/firmware/efi" {
		return fstest.MapFS{"efi": {Mode: fs.ModeDir}}.Stat("efi")
	}
	return nil, fs.ErrNotExist
}
func (fakeEFIProvider) ReadDir(string) ([]os.DirEntry, error) {
	return nil, fs.ErrNotExist
}
func (fakeEFIProvider) ReadFile(string) ([]byte, error) { return nil, fs.ErrNotExist }

func TestDirectInjectedEditAndAuxiliaryCommands(t *testing.T) {
	t.Run("direct injected edit writes modified bytes preserves mode and creates backup", func(t *testing.T) {
		dir := t.TempDir()
		fstab := filepath.Join(dir, "fstab")
		backupDir := filepath.Join(dir, "backup")
		if err := os.WriteFile(fstab, []byte("# original\n"), 0640); err != nil {
			t.Fatal(err)
		}

		deps := editor.DefaultDependencies()
		deps.Input = strings.NewReader("")
		deps.Editor = func(tempPath string) error {
			return os.WriteFile(tempPath, []byte("tmpfs /mnt/direct tmpfs defaults 0 0\n"), 0600)
		}
		env := runtimeEnv{
			stdout:     io.Discard,
			stderr:     io.Discard,
			api:        rules.StaticAPI{},
			editorDeps: deps,
		}
		seen := map[string]bool{"file": true, "backup-dir": true, "systemd-reload": true, "metadata-policy": true}
		if err := editCmdWithEnv(fstab, backupDir, "never", "best-effort", seen, env); err != nil {
			t.Fatalf("editCmdWithEnv: %v", err)
		}
		got, err := os.ReadFile(fstab)
		if err != nil || string(got) != "tmpfs /mnt/direct tmpfs defaults 0 0\n" {
			t.Fatalf("edited fstab mismatch: err=%v got=%q", err, string(got))
		}
		info, err := os.Stat(fstab)
		if err != nil || info.Mode().Perm() != 0640 {
			t.Fatalf("mode preserved mismatch: %v, %v", info, err)
		}
		archive, err := os.ReadFile(filepath.Join(backupDir, "fstab,v"))
		if err != nil || !strings.Contains(string(archive), "tmpfs /mnt/direct") {
			t.Fatalf("backup archive missing edited content: err=%v", err)
		}
	})

	t.Run("direct injected edit error preserves source and absent backup", func(t *testing.T) {
		dir := t.TempDir()
		fstab := filepath.Join(dir, "fstab")
		backupDir := filepath.Join(dir, "backup")
		if err := os.WriteFile(fstab, []byte("# keep\n"), 0640); err != nil {
			t.Fatal(err)
		}
		deps := editor.DefaultDependencies()
		deps.Editor = func(tempPath string) error {
			_ = os.WriteFile(tempPath, []byte("corrupted\n"), 0600)
			return errors.New("mock editor failure")
		}
		env := runtimeEnv{api: rules.StaticAPI{}, editorDeps: deps}
		seen := map[string]bool{"file": true, "backup-dir": true, "systemd-reload": true, "metadata-policy": true}
		if err := editCmdWithEnv(fstab, backupDir, "never", "best-effort", seen, env); err == nil {
			t.Fatal("expected error from failing editor")
		}
		got, err := os.ReadFile(fstab)
		if err != nil || string(got) != "# keep\n" {
			t.Fatalf("source mutated on failed editor: err=%v got=%q", err, string(got))
		}
		if _, err := os.Stat(filepath.Join(backupDir, "fstab,v")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("unexpected backup created on failure: %v", err)
		}
	})

	t.Run("direct uefi and manpage with injected env", func(t *testing.T) {
		c := rules.NewCache()
		c.Set("block_devices", rules.BlockDeviceInventory{
			Available: true,
			Devices: []rules.BlockDevice{{
				Path:     "/dev/sda1",
				UUID:     "1111-2222",
				FSType:   "vfat",
				PartType: "c12a7328-f81f-11d2-ba4b-00a0c93ec93b",
			}},
		})
		var out bytes.Buffer
		env := runtimeEnv{
			stdout:      &out,
			stderr:      io.Discard,
			api:         rules.NewCacheFS(c, fstest.MapFS{}),
			efiProvider: fakeEFIProvider{},
		}
		var _ uefi.EFIProvider = fakeEFIProvider{}
		if err := uefiCmdWithEnv(env, "/dev/sda1", "/efi"); err != nil {
			t.Fatalf("uefiCmdWithEnv: %v", err)
		}
		if !strings.Contains(out.String(), "/dev/sda1") || !strings.Contains(out.String(), "EFI System Partition") {
			t.Fatalf("unexpected uefi report: %q", out.String())
		}
		manPath := filepath.Join(t.TempDir(), "vifstab.1")
		if err := manpageCmdWithEnv(manPath, env); err != nil {
			t.Fatalf("manpageCmdWithEnv: %v", err)
		}
		if info, err := os.Stat(manPath); err != nil || info.Size() == 0 {
			t.Fatalf("manpage not written: %v, %v", info, err)
		}
	})
}
