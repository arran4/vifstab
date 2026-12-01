// Package cli binds generated commands to the verification and editing workflows.
package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/arran4/vifstab"
	"github.com/arran4/vifstab/cmd"
	"github.com/arran4/vifstab/internal/config"
	"github.com/arran4/vifstab/internal/diagram"
	"github.com/arran4/vifstab/internal/editor"
	"github.com/arran4/vifstab/internal/format"
	"github.com/arran4/vifstab/internal/outcome"
	"github.com/arran4/vifstab/internal/rules"
	"github.com/arran4/vifstab/internal/textinput"
	"github.com/arran4/vifstab/internal/uefi"
	"github.com/cpuguy83/go-md2man/v2/md2man"
)

type runtimeEnv struct {
	stdin       io.Reader
	stdout      io.Writer
	stderr      io.Writer
	api         rules.API
	editorDeps  editor.Dependencies
	stdinPiped  bool
	pipedSet    bool
	efiProvider uefi.EFIProvider
}

func defaultRuntimeEnv() runtimeEnv {
	return runtimeEnv{
		stdin:       os.Stdin,
		stdout:      os.Stdout,
		stderr:      os.Stderr,
		api:         rules.ActualFS{},
		editorDeps:  editor.DefaultDependencies(),
		efiProvider: uefi.ActualEFIProvider{},
	}
}

func (e runtimeEnv) withDefaults() runtimeEnv {
	if e.stdin == nil {
		e.stdin = os.Stdin
	}
	if e.stdout == nil {
		e.stdout = os.Stdout
	}
	if e.stderr == nil {
		e.stderr = os.Stderr
	}
	if e.api == nil {
		e.api = rules.ActualFS{}
	}
	if e.editorDeps.FS == nil {
		e.editorDeps.FS = editor.DefaultFS
	}
	if e.efiProvider == nil {
		e.efiProvider = uefi.ActualEFIProvider{}
	}
	return e
}

// Verify is a subcommand `vifstab verify` -- Verify fstab read-only with the caller's credentials.
//
// Flags:
//
//	file: --file (default: "/etc/fstab") File to verify or capture; - selects stdin.
//	snapshot: --snapshot (default: "") Verify an isolated TXTAR snapshot; - selects stdin.
//	capture: --capture (default: "") Save a private TXTAR support case, including failed verification; - selects stdout.
//	static: --static (default: false) Run host-independent checks; live observations remain unchecked/unknown.
//	unredacted: --unredacted (default: false) Retain sensitive values in an explicit capture.
//	seen: (flag presence) Explicitly supplied flags.
//	operands: ... No positional operands are accepted.
func Verify(file string, snapshot string, capture string, static bool, unredacted bool, seen map[string]bool, operands ...string) error {
	return verifyCmdWithEnv(file, snapshot, capture, static, unredacted, seen, defaultRuntimeEnv(), operands...)
}

func verifyCmdWithEnv(file string, snapshot string, capture string, static bool, unredacted bool, seen map[string]bool, env runtimeEnv, operands ...string) error {
	if !seen["file"] {
		file = vifstab.DefaultFile
	}
	if err := noOperands("vifstab verify", operands); err != nil {
		return err
	}
	return verifyWithEnv(file, snapshot, capture, static, unredacted, seen, env)
}

// Report prints verification findings and applies the shared blocking-severity policy.
func Report(w io.Writer, issues []rules.ValidationIssue) error {
	blocking := false
	for _, issue := range issues {
		blocking = blocking || rules.IsBlockingIssue(issue)
	}
	if blocking {
		if _, err := fmt.Fprintln(w, "Validation issues found:"); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintln(w, "Validation successful."); err != nil {
			return err
		}
		if len(issues) > 0 {
			if _, err := fmt.Fprintln(w, "Issues:"); err != nil {
				return err
			}
		}
	}
	for _, issue := range issues {
		if _, err := fmt.Fprintf(w, " - [%s] %s (Line: %s)\n", issue.Level, issue.Message, issue.Line); err != nil {
			return err
		}
	}
	if blocking {
		return &cmd.ErrExitCode{Code: 1}
	}
	return nil
}

// Edit is a subcommand `vifstab edit` -- Edit, validate and save fstab explicitly, using inherited credentials.
//
// Flags:
//
//	file: --file (default: "/etc/fstab") File to edit.
//	backupDir: --backup-dir (default: "") RCS backup directory; defaults to the caller's cache.
//	systemdReload: --systemd-reload (default: "warn") Post-save systemd handling: auto, warn or never.
//	metadataPolicy: --metadata-policy (default: "strict") Metadata preservation policy for save operations: strict, supported or best-effort.
//	seen: (flag presence) Explicitly supplied flags.
//	operands: ... No positional operands are accepted.
func Edit(file, backupDir, systemdReload, metadataPolicy string, seen map[string]bool, operands ...string) error {
	return editCmdWithEnv(file, backupDir, systemdReload, metadataPolicy, seen, defaultRuntimeEnv(), operands...)
}

func editCmdWithEnv(file, backupDir, systemdReload, metadataPolicy string, seen map[string]bool, env runtimeEnv, operands ...string) error {
	env = env.withDefaults()
	if !seen["file"] {
		file = vifstab.DefaultFile
	}
	if err := noOperands("vifstab edit", operands); err != nil {
		return err
	}
	mode := config.SystemdReloadAction(systemdReload)
	switch mode {
	case config.SystemdReloadAuto, config.SystemdReloadWarn, config.SystemdReloadNever:
	default:
		return fmt.Errorf("invalid --systemd-reload value %q; expected auto, warn or never", systemdReload)
	}
	policy, err := parseMetadataPolicy(metadataPolicy)
	if err != nil {
		return err
	}
	cfg, err := writingConfig(file, backupDir)
	if err != nil {
		return err
	}
	cfg.SystemdReload = mode
	cfg.MetadataPolicy = policy
	return applicationError(editor.EditAndLint(cfg, env.api, env.editorDeps))
}

func parseMetadataPolicy(val string) (config.MetadataPolicy, error) {
	policy := config.MetadataPolicy(val)
	switch policy {
	case config.MetadataPolicyStrict, config.MetadataPolicySupported, config.MetadataPolicyBestEffort:
		return policy, nil
	default:
		return "", fmt.Errorf("invalid --metadata-policy value %q; expected strict, supported or best-effort", val)
	}
}

func writingConfig(file, backupDir string) (config.Config, error) {
	cfg, err := config.GetDefaultConfig(file)
	if backupDir != "" {
		cfg.BackupDir = backupDir
		err = nil
	}
	return cfg, err
}

// Format is a subcommand `vifstab format` -- Print aligned fstab; writing requires --in-place.
//
// Flags:
//
//	file: --file (default: "/etc/fstab") Input file; an explicit path takes precedence over piped stdin. Use - for stdin.
//	inPlace: --in-place -i (default: false) Replace the selected file using the save and recovery workflow.
//	backupDir: --backup-dir (default: "") RCS directory for in-place formatting.
//	metadataPolicy: --metadata-policy (default: "strict") Metadata preservation policy for in-place saves: strict, supported or best-effort.
//	seen: (flag presence) Explicitly supplied flags.
//	operands: ... No positional operands are accepted.
func Format(file string, inPlace bool, backupDir, metadataPolicy string, seen map[string]bool, operands ...string) error {
	return formatCmdWithEnv(file, inPlace, backupDir, metadataPolicy, seen, defaultRuntimeEnv(), operands...)
}

func formatCmdWithEnv(file string, inPlace bool, backupDir, metadataPolicy string, seen map[string]bool, env runtimeEnv, operands ...string) error {
	env = env.withDefaults()
	if !seen["file"] {
		file = vifstab.DefaultFile
	}
	if err := noOperands("vifstab format", operands); err != nil {
		return err
	}
	if !inPlace && (seen["metadata-policy"] || seen["metadataPolicy"]) {
		return fmt.Errorf("--metadata-policy requires --in-place")
	}
	var policy config.MetadataPolicy
	if inPlace {
		var err error
		policy, err = parseMetadataPolicy(metadataPolicy)
		if err != nil {
			return err
		}
	}
	useStdin := file == "-"
	if !seen["file"] {
		if env.pipedSet {
			useStdin = env.stdinPiped
		} else {
			statter, ok := env.stdin.(interface{ Stat() (os.FileInfo, error) })
			if !ok {
				return fmt.Errorf("failed to inspect standard input: unsupported reader")
			}
			var err error
			useStdin, err = stdinIsPiped(statter)
			if err != nil {
				return err
			}
		}
	}
	if useStdin && inPlace {
		return fmt.Errorf("cannot use --in-place when reading from standard input")
	}
	input := env.stdin
	if useStdin {
		if statter, ok := env.stdin.(interface{ Stat() (os.FileInfo, error) }); ok {
			if err := textinput.Check(statter); err != nil {
				return err
			}
		}
	} else {
		f, err := textinput.Open(file)
		if err != nil {
			return fmt.Errorf("open fstab %q for formatting: %w", file, err)
		}
		defer func() { _ = f.Close() }()
		input = f
	}
	if !inPlace {
		return format.Format(input, env.stdout)
	}
	var formatted bytes.Buffer
	if err := format.Format(input, &formatted); err != nil {
		return fmt.Errorf("format failed: %w", err)
	}
	cfg, err := writingConfig(file, backupDir)
	if err != nil {
		return err
	}
	cfg.MetadataPolicy = policy
	return applicationError(editor.SaveWithoutValidation(cfg, formatted.Bytes(), env.editorDeps))
}

func stdinIsPiped(input interface{ Stat() (os.FileInfo, error) }) (bool, error) {
	info, err := input.Stat()
	if err != nil {
		return false, fmt.Errorf("failed to inspect standard input: %w", err)
	}
	return info.Mode()&os.ModeCharDevice == 0, nil
}

// Diagram is a subcommand `vifstab diagram` -- Print a partition diagram.
//
// Flags:
//
//	devices: @1 1...1 Device or disk image.
func Diagram(devices ...string) error { return diagram.Print(os.Stdout, devices[0]) }

func diagramCmdWithEnv(env runtimeEnv, devices ...string) error {
	env = env.withDefaults()
	return diagram.Print(env.stdout, devices[0])
}

// UEFI is a subcommand `vifstab uefi` -- Experimental live firmware correlation; unavailable observations remain unknown.
//
// Flags:
//
//	operands: @1 2...2 Device identity and mountpoint to correlate.
func UEFI(operands ...string) error {
	return uefiCmdWithEnv(defaultRuntimeEnv(), operands...)
}

func uefiCmdWithEnv(env runtimeEnv, operands ...string) error {
	env = env.withDefaults()
	device, mountpoint := operands[0], operands[1]
	info, err := uefi.Analyze(env.api, env.efiProvider, device, mountpoint)
	if err != nil {
		return err
	}
	_, err = fmt.Fprint(env.stdout, uefi.FormatReport(info, device))
	return err
}

// Manpage is a subcommand `vifstab manpage` -- Generate the manual page explicitly.
//
// Flags:
//
//	output: --output (default: "vifstab.1") Destination file.
//	operands: ... No positional operands are accepted.
func Manpage(output string, operands ...string) error {
	return manpageCmdWithEnv(output, defaultRuntimeEnv(), operands...)
}

func manpageCmdWithEnv(output string, env runtimeEnv, operands ...string) error {
	env = env.withDefaults()
	if err := noOperands("vifstab manpage", operands); err != nil {
		return err
	}
	if err := os.WriteFile(output, md2man.Render(vifstab.ManpageMarkdown), 0644); err != nil {
		return fmt.Errorf("write manpage %q: %w", output, err)
	}
	return nil
}

func applicationError(err error) error {
	var result *outcome.ApplicationOutcome
	if errors.As(err, &result) {
		return &cmd.ErrExitCode{Code: result.ExitCode, Err: result.Err}
	}
	return err
}

// noOperands validates action inputs before any I/O. Command routing remains
// entirely generated; gosubc's Go flag backend permits unbound operands.
func noOperands(path string, operands []string) error {
	if len(operands) == 0 {
		return nil
	}
	return &cmd.UsageError{CommandPath: path, Kind: cmd.UsageInvalidArguments, Message: fmt.Sprintf("unexpected arguments: %q", operands)}
}
