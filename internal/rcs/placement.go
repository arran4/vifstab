package rcs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultSystemArchiveDir is the default state directory for system fstab RCS archives.
const DefaultSystemArchiveDir = "/var/lib/vifstab"

// ArchiveLocation describes a placement candidate, not permission to create or
// modify it. Recheck selection before committing a save.
type ArchiveLocation struct {
	Path     string
	Existing bool
	Enabled  bool
}

type ArchiveLookup interface {
	Stat(string) (os.FileInfo, error)
	Lstat(string) (os.FileInfo, error)
}

// SelectArchive discovers conventional archives for a resolved effective file
// path. systemFile is supplied by the caller after identifying the system
// fstab. systemDir is injected so tests never consult host state.
// An ordinary file opts in through an existing archive, an RCS directory,
// explicit enablement, or an explicit backup directory.
// explicitDir takes precedence, but the caller must establish ownership if a
// shared explicit directory could collide with an unrelated source.
func SelectArchive(fs ArchiveLookup, source, explicitDir, systemDir string, systemFile, enable bool) (ArchiveLocation, error) {
	if fs == nil {
		return ArchiveLocation{}, fmt.Errorf("archive lookup is unavailable")
	}
	if !filepath.IsAbs(source) || filepath.Clean(source) != source || strings.ContainsRune(source, 0) || source == string(filepath.Separator) {
		return ArchiveLocation{}, fmt.Errorf("archive selection requires a resolved absolute file path")
	}
	base := filepath.Base(source) + ",v"
	parent := filepath.Dir(source)
	adjacent := source + ",v"
	rcsDir := filepath.Join(parent, "RCS")
	conventional := filepath.Join(rcsDir, base)
	candidate := func(path string) (ArchiveLocation, error) {
		info, err := fs.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return ArchiveLocation{Path: path}, nil
		}
		if err != nil {
			return ArchiveLocation{}, fmt.Errorf("inspect archive %q: %w", path, err)
		}
		if info == nil || !info.Mode().IsRegular() {
			return ArchiveLocation{}, fmt.Errorf("archive %q is not a regular file", path)
		}
		return ArchiveLocation{Path: path, Existing: true}, nil
	}
	directory := func(path string) (bool, error) {
		info, err := fs.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			// A dangling symlink is not a missing directory that we may create.
			if _, linkErr := fs.Lstat(path); linkErr == nil {
				return false, fmt.Errorf("archive directory %q cannot be resolved", path)
			} else if !errors.Is(linkErr, os.ErrNotExist) {
				return false, linkErr
			}
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("inspect archive directory %q: %w", path, err)
		}
		if info == nil || !info.IsDir() {
			return false, fmt.Errorf("archive directory %q is not a directory", path)
		}
		return true, nil
	}
	external := func(dir, archiveName string) (ArchiveLocation, error) {
		if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || strings.ContainsRune(dir, 0) {
			return ArchiveLocation{}, fmt.Errorf("archive directory must be a resolved absolute path")
		}
		if _, err := directory(dir); err != nil {
			return ArchiveLocation{}, err
		}
		return candidate(filepath.Join(dir, archiveName))
	}
	if explicitDir != "" {
		loc, err := external(explicitDir, base)
		loc.Enabled = err == nil
		return loc, err
	}
	a, err := candidate(adjacent)
	if err != nil {
		return ArchiveLocation{}, err
	}
	hasRCS, err := directory(rcsDir)
	if err != nil {
		return ArchiveLocation{}, err
	}
	b := ArchiveLocation{Path: conventional}
	if hasRCS {
		b, err = candidate(conventional)
		if err != nil {
			return ArchiveLocation{}, err
		}
	}
	if a.Existing && b.Existing {
		return ArchiveLocation{}, fmt.Errorf("ambiguous RCS histories %q and %q", a.Path, b.Path)
	}
	local := a
	if b.Existing || !a.Existing && hasRCS {
		local = b
	}
	local.Enabled = systemFile || enable || local.Existing || hasRCS
	if !systemFile {
		return local, nil
	}
	if systemDir == "" {
		if local.Existing || hasRCS {
			return local, nil
		}
		return ArchiveLocation{}, fmt.Errorf("system archive directory has not been selected")
	}
	system, err := external(systemDir, "fstab,v")
	if err != nil {
		return ArchiveLocation{}, err
	}
	if local.Existing || hasRCS {
		if system.Existing && system.Path != local.Path {
			return ArchiveLocation{}, fmt.Errorf("competing system and conventional RCS histories %q and %q", system.Path, local.Path)
		}
		return local, nil
	}
	system.Enabled = true
	return system, nil
}
