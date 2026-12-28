package editor

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/arran4/vifstab/internal/config"
	"github.com/arran4/vifstab/internal/rcs"
	"github.com/arran4/vifstab/internal/rules"
	_ "github.com/arran4/vifstab/internal/rules/builtin" // Register rules
	"github.com/arran4/vifstab/internal/rules/core"
	"github.com/arran4/vifstab/internal/systemd"
	"github.com/arran4/vifstab/internal/textinput"
)

type TempFile interface {
	io.WriteCloser
	Name() string
	Chmod(mode os.FileMode) error
	Sync() error
}

// FS provides filesystem operations to allow mocking
type FS interface {
	ReadFile(name string) ([]byte, error)
	WriteFile(name string, data []byte, perm os.FileMode) error
	MkdirAll(path string, perm os.FileMode) error
	Rename(oldpath, newpath string) error
	Stat(name string) (os.FileInfo, error)
	Lstat(name string) (os.FileInfo, error)
	EvalSymlinks(path string) (string, error)
	SameFile(a, b os.FileInfo) bool
	CreateTemp(dir, pattern string) (TempFile, error)
	Remove(name string) error
	SyncDir(name string) error
	Chown(name string, uid, gid int) error
	Getxattr(path, name string) ([]byte, error)
	Setxattr(path, name string, value []byte) error
	Listxattr(path string) ([]string, error)
	Removexattr(path, name string) error
}

type osFS struct{}

func (osFS) ReadFile(name string) ([]byte, error) { return textinput.ReadFile(name) }
func (osFS) WriteFile(name string, data []byte, perm os.FileMode) error {
	return os.WriteFile(name, data, perm)
}
func (osFS) MkdirAll(path string, perm os.FileMode) error { return os.MkdirAll(path, perm) }
func (osFS) Rename(oldpath, newpath string) error         { return os.Rename(oldpath, newpath) }
func (osFS) Stat(name string) (os.FileInfo, error)        { return os.Stat(name) }
func (osFS) Lstat(name string) (os.FileInfo, error)       { return os.Lstat(name) }
func (osFS) EvalSymlinks(path string) (string, error)     { return filepath.EvalSymlinks(path) }
func (osFS) SameFile(a, b os.FileInfo) bool               { return os.SameFile(a, b) }
func (osFS) CreateTemp(dir, pattern string) (TempFile, error) {
	return os.CreateTemp(dir, pattern)
}
func (osFS) Remove(name string) error { return os.Remove(name) }
func (osFS) SyncDir(name string) error {
	d, err := os.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}
func (osFS) Chown(name string, uid, gid int) error          { return os.Chown(name, uid, gid) }
func (osFS) Getxattr(path, name string) ([]byte, error)     { return osGetxattr(path, name) }
func (osFS) Setxattr(path, name string, value []byte) error { return osSetxattr(path, name, value) }
func (osFS) Listxattr(path string) ([]string, error)        { return osListxattr(path) }
func (osFS) Removexattr(path, name string) error            { return osRemovexattr(path, name) }

var DefaultFS FS = osFS{}

type rcsFSAdapter struct {
	fs FS
}

func (a rcsFSAdapter) MkdirAll(path string, perm os.FileMode) error {
	return a.fs.MkdirAll(path, perm)
}

func (a rcsFSAdapter) Stat(name string) (os.FileInfo, error) {
	return a.fs.Stat(name)
}

func (a rcsFSAdapter) ReadFile(name string) ([]byte, error) {
	return a.fs.ReadFile(name)
}

func (a rcsFSAdapter) Rename(oldpath, newpath string) error {
	return a.fs.Rename(oldpath, newpath)
}

func (a rcsFSAdapter) Remove(name string) error {
	return a.fs.Remove(name)
}

func (a rcsFSAdapter) WriteFile(name string, data []byte, perm os.FileMode) error {
	return a.fs.WriteFile(name, data, perm)
}

func (a rcsFSAdapter) CreateTemp(dir, pattern string) (rcs.TempFile, error) {
	return a.fs.CreateTemp(dir, pattern)
}

func (a rcsFSAdapter) SyncDir(name string) error {
	return a.fs.SyncDir(name)
}

var _ rcs.FS = rcsFSAdapter{}

// Dependencies contains the side-effecting services used by the edit workflow.
// Supplying it explicitly keeps tests on the same production path as the CLI.
type Dependencies struct {
	FS        FS
	Systemd   systemd.Manager
	Editor    func(path string) error
	Input     io.Reader
	Output    io.Writer
	ErrOutput io.Writer
}

func DefaultDependencies() Dependencies {
	return Dependencies{FS: DefaultFS, Systemd: systemd.NewManager(nil)}
}

func (d Dependencies) withDefaults() Dependencies {
	if d.FS == nil {
		d.FS = DefaultFS
	}
	if d.Systemd == nil {
		d.Systemd = systemd.NewManager(nil)
	}
	if d.Input == nil {
		d.Input = os.Stdin
	}
	if d.Output == nil {
		d.Output = os.Stdout
	}
	if d.ErrOutput == nil {
		d.ErrOutput = os.Stderr
	}
	return d
}

func EditAndLint(cfg config.Config, api rules.API, deps Dependencies) error {
	deps = deps.withDefaults()
	original, origContent, err := snapshotDestination(cfg.FilePath, deps.FS)
	if err != nil {
		return fmt.Errorf("snapshot fstab %q before editing: %w", cfg.FilePath, err)
	}

	// 1. Copy target file to temp
	tempFile, err := os.CreateTemp("", "vifstab-*")
	if err != nil {
		return fmt.Errorf("create editor temporary file for %q: %w", cfg.FilePath, err)
	}
	keepTemp := false
	defer func() {
		if !keepTemp {
			_ = os.Remove(tempFile.Name())
		}
	}()

	if n, err := tempFile.Write(origContent); err != nil || n != len(origContent) {
		if err == nil {
			err = io.ErrShortWrite
		}
		_ = tempFile.Close()
		return fmt.Errorf("write editor temporary file %q for %q: %w", tempFile.Name(), cfg.FilePath, err)
	}
	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("close editor temporary file %q for %q: %w", tempFile.Name(), cfg.FilePath, err)
	}

	if deps.Editor == nil {
		editorParts, err := editorCommandFromEnvironment()
		if err != nil {
			return err
		}
		deps.Editor = func(path string) error {
			cmdArgs := append(editorParts[1:], "--", path)
			cmd := exec.Command(editorParts[0], cmdArgs...)
			cmd.Stdin = os.Stdin
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			return cmd.Run()
		}
	}

	blockingValidationPassed := false
	for {
		// 2. Open Editor
		if err := deps.Editor(tempFile.Name()); err != nil {
			return fmt.Errorf("run editor for %q: %w", cfg.FilePath, err)
		}

		// 3. Read and Lint
		f, err := textinput.Open(tempFile.Name())
		if err != nil {
			return fmt.Errorf("open edited temporary file %q for %q: %w", tempFile.Name(), cfg.FilePath, err)
		}

		entries, err := core.ParseFstab(f)
		_ = f.Close()
		if err != nil {
			return fmt.Errorf("failed to parse edited temporary file %q for %q: %w", tempFile.Name(), cfg.FilePath, err)
		}

		// Run rules
		ctx := rules.WithTargetFstab(context.Background(), cfg.FilePath)
		allIssues, err := lintEntriesWithContext(ctx, entries, api)
		if err != nil {
			return err
		}

		var issueCount int
		for _, s := range allIssues {
			if rules.IsBlockingIssue(s) {
				issueCount++
			}
		}

		if issueCount == 0 {
			blockingValidationPassed = true
			if len(allIssues) > 0 {
				fmt.Println("Validation successful, but issues were noted:")
				for _, s := range allIssues {
					fmt.Printf(" - [%s] %s (Line: %s)\n", s.Level, s.Message, s.Line)
				}
			}
			break // Valid
		}

		// 4. Invalid, Prompt user
		fmt.Println("Validation issues found:")
		for _, s := range allIssues {
			fmt.Printf(" - [%s] %s (Line: %s)\n", s.Level, s.Message, s.Line)
		}

		_, _ = fmt.Fprint(deps.Output, "What now? (e)dit again, (c)ontinue and save anyway, (q)uit without saving: ")
		choiceLine, readErr := bufio.NewReader(deps.Input).ReadString('\n')
		choice := strings.TrimSpace(choiceLine)
		if readErr != nil && choice == "" {
			if errors.Is(readErr, io.EOF) {
				return fmt.Errorf("read validation prompt for %q: %w", cfg.FilePath, io.EOF)
			}
			return fmt.Errorf("read validation prompt for %q: %w", cfg.FilePath, readErr)
		}

		if choice == "c" || choice == "C" {
			break
		} else if choice == "q" || choice == "Q" {
			_, _ = fmt.Fprintln(deps.Output, "Aborted.")
			return nil
		}
		// otherwise loop back to edit
	}

	// 5. Save and Version
	content, err := textinput.ReadFile(tempFile.Name())
	if err != nil {
		return fmt.Errorf("read edited temporary file %q for saving %q: %w", tempFile.Name(), cfg.FilePath, err)
	}

	res, err := commitEditSnapshot(cfg, content, blockingValidationPassed, deps, &original)
	if err != nil && !res.Saved {
		if errors.Is(err, ErrConflict) {
			retain, handledErr := handleEditConflictPrompt(deps, origContent, content, err)
			if handledErr != nil {
				return handledErr
			}
			if !retain {
				return err
			}
		}
		if res.RecoveryPath != "" {
			return &RecoveryError{Path: res.RecoveryPath, Err: err}
		}
		path, recoveryErr := preserveRecovery(content, deps.FS)
		if recoveryErr != nil {
			// Keep the original editor copy as a last resort if a new private
			// recovery copy cannot be written. Never discard the user's edits.
			keepTemp = true
			return fmt.Errorf("%w; failed to create recovery copy: %w; edited file retained at %q", err, recoveryErr, tempFile.Name())
		}
		return &RecoveryError{Path: path, Err: err}
	}
	return err
}

func handleEditConflictPrompt(deps Dependencies, original, edited []byte, conflictErr error) (retain bool, err error) {
	reader := bufio.NewReader(deps.Input)
	for {
		_, _ = fmt.Fprintf(deps.Output, "Conflict: %v\n", conflictErr)
		_, _ = fmt.Fprint(deps.Output, "What now? (p)rint edited content, (d)iff against original, (r)etain recovery copy, (q)uit without saving: ")
		line, readErr := reader.ReadString('\n')
		choice := strings.ToLower(strings.TrimSpace(line))
		if readErr != nil && choice == "" {
			if errors.Is(readErr, io.EOF) {
				// Non-interactive stdin defaults to preserving a recovery copy.
				return true, nil
			}
			return true, nil
		}
		switch choice {
		case "p", "print":
			_, _ = fmt.Fprint(deps.Output, string(edited))
			if len(edited) > 0 && edited[len(edited)-1] != '\n' {
				_, _ = fmt.Fprintln(deps.Output)
			}
		case "d", "diff":
			writeLineDiff(deps.Output, original, edited)
		case "r", "retain":
			return true, nil
		case "q", "quit":
			return false, nil
		default:
			_, _ = fmt.Fprintln(deps.Output, "Please enter p, d, r, or q.")
		}
	}
}

func writeLineDiff(w io.Writer, original, edited []byte) {
	origLines := strings.SplitAfter(string(original), "\n")
	editLines := strings.SplitAfter(string(edited), "\n")
	_, _ = fmt.Fprintln(w, "--- original")
	_, _ = fmt.Fprintln(w, "+++ edited")
	maxLen := len(origLines)
	if len(editLines) > maxLen {
		maxLen = len(editLines)
	}
	for i := 0; i < maxLen; i++ {
		var o, e string
		var hasO, hasE bool
		if i < len(origLines) && origLines[i] != "" {
			o, hasO = origLines[i], true
		}
		if i < len(editLines) && editLines[i] != "" {
			e, hasE = editLines[i], true
		}
		if hasO && hasE && o == e {
			_, _ = fmt.Fprintf(w, " %s", o)
			if !strings.HasSuffix(o, "\n") {
				_, _ = fmt.Fprintln(w)
			}
			continue
		}
		if hasO {
			_, _ = fmt.Fprintf(w, "-%s", o)
			if !strings.HasSuffix(o, "\n") {
				_, _ = fmt.Fprintln(w)
			}
		}
		if hasE {
			_, _ = fmt.Fprintf(w, "+%s", e)
			if !strings.HasSuffix(e, "\n") {
				_, _ = fmt.Fprintln(w)
			}
		}
	}
}

func editorCommandFromEnvironment() ([]string, error) {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}

	var editorParts []string
	if editor != "" {
		var err error
		editorParts, err = SplitEditorCommand(editor)
		if err != nil {
			return nil, fmt.Errorf("failed to parse editor command: %w", err)
		}
	}

	if len(editorParts) == 0 {
		editorParts = []string{"vi"}
	}

	for _, part := range editorParts {
		if part == "--" {
			return nil, fmt.Errorf("editor arguments may not contain \"--\"")
		}
	}

	return editorParts, nil
}

// SaveResult captures the success or failure of distinct stages in the save pipeline.
type SaveResult struct {
	Saved             bool
	VersioningEnabled bool
	Versioned         bool
	RecoveryPath      string
	Warnings          []string
	Err               error
}

// SaveAndVersion saves the given content to the target file and versions it using RCS.
// It deliberately has no post-save systemd side effects.
//
// Durability guarantee:
// On supported systems, this function provides crash durability against sudden power loss.
// It writes to a temporary file, applies metadata, syncs the file data to disk, closes it,
// atomically renames it over the target, and finally syncs the containing directory to
// ensure the directory entry metadata is persisted.
func SaveAndVersion(cfg config.Config, content []byte, fsLayer FS) SaveResult {
	return saveAndVersion(cfg, content, fsLayer, nil)
}

func saveAndVersion(cfg config.Config, content []byte, fsLayer FS, original *destinationSnapshot) SaveResult {
	if fsLayer == nil {
		fsLayer = DefaultFS
	}

	var res SaveResult

	target, err := resolveTarget(cfg.FilePath, fsLayer)
	if err != nil {
		res.Err = err
		return res
	}

	dir := filepath.Dir(target.path)
	tmpDest, err := fsLayer.CreateTemp(dir, "vifstab-tmp-*")
	if err != nil {
		res.Err = fmt.Errorf("failed to create temporary destination file in %q for %q: %w", dir, target.path, err)
		return res
	}
	defer func() { _ = fsLayer.Remove(tmpDest.Name()) }()

	if n, err := tmpDest.Write(content); err != nil || n != len(content) {
		if err == nil {
			err = io.ErrShortWrite
		}
		_ = tmpDest.Close()
		res.Err = fmt.Errorf("failed to write to temporary destination file %q for %q: %w", tmpDest.Name(), target.path, err)
		return res
	}
	if target.info != nil {
		meta := extractTargetMetadata(target.path, target.info, fsLayer)
		warnings, metaErr := applyAndVerifyMetadata(tmpDest.Name(), tmpDest, meta, cfg.MetadataPolicy, fsLayer)
		if len(warnings) > 0 {
			res.Warnings = append(res.Warnings, warnings...)
		}
		if metaErr != nil {
			_ = tmpDest.Close()
			_ = fsLayer.Remove(tmpDest.Name())
			recPath, recErr := preserveRecovery(content, fsLayer)
			if recErr == nil {
				res.RecoveryPath = recPath
				res.Err = fmt.Errorf("%w; edited content recovered at %q", metaErr, recPath)
			} else {
				res.Err = metaErr
			}
			return res
		}
	}

	if err := tmpDest.Sync(); err != nil {
		_ = tmpDest.Close()
		res.Err = fmt.Errorf("failed to sync temporary destination file %q for %q: %w", tmpDest.Name(), target.path, err)
		return res
	}

	if err := tmpDest.Close(); err != nil {
		res.Err = fmt.Errorf("failed to close temporary destination file %q for %q: %w", tmpDest.Name(), target.path, err)
		return res
	}

	// Refuse a detected link retargeting while preparing the replacement. This
	// is an optimistic check, not protection from hostile directory races.
	current, err := resolveTarget(cfg.FilePath, fsLayer)
	if err != nil {
		res.Err = fmt.Errorf("failed to recheck destination %q before replacement: %w", cfg.FilePath, err)
		return res
	}
	if current.path != target.path {
		res.Err = fmt.Errorf("replace destination %q (symlink target changed from %q to %q): %w", cfg.FilePath, target.path, current.path, ErrConflict)
		return res
	}
	if original != nil {
		if err := original.check(cfg.FilePath, fsLayer); err != nil {
			res.Err = err
			return res
		}
	}
	if err := fsLayer.Rename(tmpDest.Name(), target.path); err != nil {
		res.Err = fmt.Errorf("failed to replace destination file %q from %q: %w", target.path, tmpDest.Name(), err)
		return res
	}

	res.Saved = true

	if err := fsLayer.SyncDir(dir); err != nil {
		res.Err = errors.Join(res.Err, fmt.Errorf("failed to sync directory %q after replacing %q: %w", dir, target.path, err))
	}

	if cfg.BackupDir != "" {
		res.VersioningEnabled = true
		rcsCfg := rcs.Config{Dir: cfg.BackupDir}
		if err := rcs.Update(cfg.FilePath, content, rcsCfg, rcsFSAdapter{fs: fsLayer}); err != nil {
			res.Err = errors.Join(res.Err, fmt.Errorf("rcs update failed for %q in %q: %w", cfg.FilePath, cfg.BackupDir, err))
			return res
		}
		res.Versioned = true
	}

	return res
}

// commitEdit commits an edited fstab before considering any systemd action.
// A user may save after blocking validation fails, but that save is never
// eligible for an automatic reload and receives the conservative warning.
func commitEdit(cfg config.Config, content []byte, blockingValidationPassed bool, deps Dependencies) error {
	_, err := commitEditSnapshot(cfg, content, blockingValidationPassed, deps, nil)
	return err
}

func commitEditSnapshot(cfg config.Config, content []byte, blockingValidationPassed bool, deps Dependencies, original *destinationSnapshot) (SaveResult, error) {
	deps = deps.withDefaults()
	res := saveAndVersion(cfg, content, deps.FS, original)

	var sysErr error
	if res.Saved {
		if res.Err == nil {
			_, _ = fmt.Fprintln(deps.Output, "Saved successfully.")
		} else {
			_, _ = fmt.Fprintf(deps.ErrOutput, "warning: %q was replaced, but post-save durability or history failed: %v\n", cfg.FilePath, res.Err)
		}
		for _, w := range res.Warnings {
			_, _ = fmt.Fprintf(deps.ErrOutput, "warning: %s\n", w)
		}
		sysErr = handlePostSaveSystemd(cfg, deps.Systemd, blockingValidationPassed && res.Err == nil)
	}

	return res, errors.Join(res.Err, sysErr)
}

// SaveWithoutValidation saves content produced by a workflow that has not
// passed blocking editor validation, then conservatively reports stale systemd
// state. It never performs an automatic reload.
func SaveWithoutValidation(cfg config.Config, content []byte, deps Dependencies) error {
	return saveWithoutValidation(cfg, content, deps, nil)
}

// FormatInPlace derives output from the same source snapshot checked before
// replacement. A conflict leaves the source untouched; retrying can regenerate
// formatting without a recovery copy.
func FormatInPlace(cfg config.Config, deps Dependencies, formatter func(io.Reader, io.Writer) error) error {
	deps = deps.withDefaults()
	original, content, err := snapshotDestination(cfg.FilePath, deps.FS)
	if err != nil {
		return fmt.Errorf("open fstab file %q for formatting: %w", cfg.FilePath, err)
	}
	if original.target.info == nil {
		return fmt.Errorf("open fstab file %q for formatting: %w", cfg.FilePath, os.ErrNotExist)
	}
	var formatted bytes.Buffer
	if err := formatter(bytes.NewReader(content), &formatted); err != nil {
		return fmt.Errorf("format fstab file %q: %w", cfg.FilePath, err)
	}
	if err := saveWithoutValidation(cfg, formatted.Bytes(), deps, &original); err != nil {
		return fmt.Errorf("save formatted fstab file %q: %w", cfg.FilePath, err)
	}
	return nil
}

func saveWithoutValidation(cfg config.Config, content []byte, deps Dependencies, original *destinationSnapshot) error {
	deps = deps.withDefaults()
	res := saveAndVersion(cfg, content, deps.FS, original)
	for _, warning := range res.Warnings {
		_, _ = fmt.Fprintf(deps.ErrOutput, "warning: %s\n", warning)
	}

	var sysErr error
	if res.Saved {
		if res.Err != nil {
			_, _ = fmt.Fprintf(deps.ErrOutput, "warning: %q was replaced, but post-save durability or history failed: %v\n", cfg.FilePath, res.Err)
		}
		sysErr = handlePostSaveSystemd(cfg, deps.Systemd, false)
	}

	return errors.Join(res.Err, sysErr)
}

// HandleSystemdReload performs the configured post-save action after
// successful blocking validation.
func HandleSystemdReload(cfg config.Config, sm systemd.Manager) error {
	return handlePostSaveSystemd(cfg, sm, true)
}

func handlePostSaveSystemd(cfg config.Config, sm systemd.Manager, autoEligible bool) error {
	if cfg.FilePath != "/etc/fstab" || !sm.IsActive() {
		return nil
	}

	switch cfg.SystemdReload {
	case config.SystemdReloadAuto:
		if !autoEligible {
			printStaleSystemdWarning()
			return nil
		}
		if err := sm.Reload(); err != nil {
			return fmt.Errorf("fstab saved, but systemd daemon-reload failed: %w", err)
		}
		fmt.Println("note: systemd daemon-reload completed.")
	case config.SystemdReloadWarn, "":
		printStaleSystemdWarning()
	case config.SystemdReloadNever:
		// Do nothing.
	}
	return nil
}

func printStaleSystemdWarning() {
	fmt.Println("warning: systemd mount-unit state predates this fstab change.")
	fmt.Println("run: systemctl daemon-reload")
	fmt.Println("note: currently mounted filesystems may also require a remount or reboot.")
}
