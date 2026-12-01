package rcs

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type archiveFixture map[string]os.FileMode

func (a archiveFixture) Stat(path string) (os.FileInfo, error) {
	return a.Lstat(path)
}

func (a archiveFixture) Lstat(path string) (os.FileInfo, error) {
	mode, ok := a[path]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return archiveInfo{mode: mode, name: filepath.Base(path)}, nil
}

type archiveInfo struct {
	mode os.FileMode
	name string
}

func (i archiveInfo) Name() string       { return i.name }
func (i archiveInfo) Size() int64        { return 0 }
func (i archiveInfo) Mode() os.FileMode  { return i.mode }
func (i archiveInfo) ModTime() time.Time { return time.Time{} }
func (i archiveInfo) IsDir() bool        { return i.mode.IsDir() }
func (i archiveInfo) Sys() any           { return nil }

func TestConventionalArchiveDiscovery(t *testing.T) {
	const root = "/fixture"
	for _, tc := range []struct {
		name                                                                      string
		adjacent, rcsDir, rcsArchive, systemArchive, systemFile, explicit, enable bool
		want                                                                      string
		active, existing, fail                                                    bool
	}{
		{name: "ordinary no opt-in", want: "sample,v"},
		{name: "explicit enable adjacent", enable: true, want: "sample,v", active: true},
		{name: "existing RCS directory", rcsDir: true, want: "RCS/sample,v", active: true},
		{name: "existing adjacent beats empty RCS directory", adjacent: true, rcsDir: true, want: "sample,v", active: true, existing: true},
		{name: "existing conventional archive", rcsDir: true, rcsArchive: true, want: "RCS/sample,v", active: true, existing: true},
		{name: "both histories", adjacent: true, rcsDir: true, rcsArchive: true, fail: true},
		{name: "system default", systemFile: true, want: "state/fstab,v", active: true},
		{name: "system RCS directory override", systemFile: true, rcsDir: true, want: "RCS/sample,v", active: true},
		{name: "system existing adjacent override", systemFile: true, adjacent: true, want: "sample,v", active: true, existing: true},
		{name: "competing system history", systemFile: true, systemArchive: true, rcsDir: true, fail: true},
		{name: "explicit override", explicit: true, adjacent: true, rcsDir: true, rcsArchive: true, want: "explicit/sample,v", active: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := archiveFixture{}
			if tc.rcsDir {
				f[root+"/RCS"] = os.ModeDir | 0700
			}
			if tc.adjacent {
				f[root+"/sample,v"] = 0600
			}
			if tc.rcsArchive {
				f[root+"/RCS/sample,v"] = 0600
			}
			if tc.systemArchive {
				f[root+"/state"] = os.ModeDir | 0700
				f[root+"/state/fstab,v"] = 0600
			}
			explicit := ""
			if tc.explicit {
				explicit = root + "/explicit"
			}
			got, err := SelectArchive(f, root+"/sample", explicit, root+"/state", tc.systemFile, tc.enable)
			if tc.fail {
				if err == nil {
					t.Fatal("ambiguous history accepted")
				}
				return
			}
			if err != nil || got.Path != filepath.Join(root, tc.want) || got.Enabled != tc.active || got.Existing != tc.existing {
				t.Fatalf("got %+v %v, want %s enabled=%v existing=%v", got, err, tc.want, tc.active, tc.existing)
			}
		})
	}
}

func TestArchiveSelectionRefusesNonregularAndUnresolvedPaths(t *testing.T) {
	f := archiveFixture{"/fixture/sample,v": os.ModeSymlink | 0777}
	if _, err := SelectArchive(f, "/fixture/sample", "", "", false, false); err == nil {
		t.Fatal("archive symlink accepted")
	}
	if _, err := SelectArchive(f, "relative/path", "", "", false, false); err == nil {
		t.Fatal("relative unresolved source accepted")
	}
	if _, err := SelectArchive(f, "/fixture/other", "", "", true, false); err == nil {
		t.Fatal("invented system default")
	}
}

type splitLookup struct {
	stat  archiveFixture
	lstat archiveFixture
}

func (s splitLookup) Stat(path string) (os.FileInfo, error)  { return s.stat.Stat(path) }
func (s splitLookup) Lstat(path string) (os.FileInfo, error) { return s.lstat.Lstat(path) }

func TestArchiveSelectionEdgeCases(t *testing.T) {
	t.Run("symlinked RCS directory is usable", func(t *testing.T) {
		lookup := splitLookup{
			stat:  archiveFixture{"/fixture/RCS": os.ModeDir | 0700},
			lstat: archiveFixture{"/fixture/RCS": os.ModeSymlink | 0777},
		}
		got, err := SelectArchive(lookup, "/fixture/sample", "", "", false, false)
		if err != nil || got.Path != "/fixture/RCS/sample,v" || !got.Enabled || got.Existing {
			t.Fatalf("symlinked RCS dir failed: got %+v err=%v", got, err)
		}
	})

	t.Run("dangling RCS symlink is rejected", func(t *testing.T) {
		lookup := splitLookup{
			stat:  archiveFixture{},
			lstat: archiveFixture{"/fixture/RCS": os.ModeSymlink | 0777},
		}
		if _, err := SelectArchive(lookup, "/fixture/sample", "", "", false, false); err == nil {
			t.Fatal("dangling RCS symlink accepted")
		}
	})

	t.Run("system fstab alias keeps fstab,v under default system archive dir", func(t *testing.T) {
		got, err := SelectArchive(archiveFixture{}, "/etc/fstab.local", "", DefaultSystemArchiveDir, true, false)
		if err != nil || got.Path != DefaultSystemArchiveDir+"/fstab,v" || !got.Enabled {
			t.Fatalf("system alias archive mismatch: got %+v err=%v", got, err)
		}
	})
}
