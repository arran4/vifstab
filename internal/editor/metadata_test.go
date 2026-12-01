package editor

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"testing/fstest"

	"github.com/arran4/vifstab/internal/config"
)

type chownCountingFS struct {
	*mockFS
	chownCalls int
}

func (f *chownCountingFS) CreateTemp(dir, pattern string) (TempFile, error) {
	tf, err := f.mockFS.CreateTemp(dir, pattern)
	if err != nil {
		return nil, err
	}
	return &chownCountingTempFile{TempFile: tf, parent: f}, nil
}

func (f *chownCountingFS) Chown(name string, uid, gid int) error {
	f.chownCalls++
	return f.mockFS.Chown(name, uid, gid)
}

type chownCountingTempFile struct {
	TempFile
	parent *chownCountingFS
}

func (t *chownCountingTempFile) Chown(uid, gid int) error {
	t.parent.chownCalls++
	if c, ok := t.TempFile.(TempFileChowner); ok {
		return c.Chown(uid, gid)
	}
	return nil
}

func TestMetadata_SkipsUnnecessaryChown(t *testing.T) {
	dest := "/etc/fstab"
	fs := &chownCountingFS{
		mockFS: &mockFS{
			mfs: fstest.MapFS{
				"etc/fstab": {Data: []byte("LABEL=root / ext4 defaults 0 1\n"), Mode: 0644},
			},
			uids: map[string]int{"etc/fstab": 0},
			gids: map[string]int{"etc/fstab": 0},
		},
	}

	res := SaveAndVersion(config.Config{FilePath: dest}, []byte("LABEL=root / ext4 defaults,noatime 0 1\n"), fs)
	if !res.Saved || res.Err != nil {
		t.Fatalf("unexpected save result: %+v", res)
	}
	if fs.chownCalls != 0 {
		t.Fatalf("expected unnecessary chown to be skipped, got %d calls", fs.chownCalls)
	}
}

func TestMetadata_BestEffort_ChownFailure(t *testing.T) {
	dest := "/etc/fstab"
	fs := &chownCountingFS{
		mockFS: &mockFS{
			mfs: fstest.MapFS{
				"etc/fstab": {Data: []byte("LABEL=root / ext4 defaults 0 1\n"), Mode: 0644},
			},
			uids: map[string]int{"etc/fstab": 1000},
			gids: map[string]int{"etc/fstab": 1000},
			faults: map[string]error{
				"destination.temp.chown": errors.New("operation not permitted"),
			},
		},
	}

	cfg := config.Config{
		FilePath:       dest,
		MetadataPolicy: config.MetadataPolicyBestEffort,
	}

	newContent := []byte("LABEL=root / ext4 defaults,noatime 0 1\n")
	res := SaveAndVersion(cfg, newContent, fs)

	if !res.Saved {
		t.Fatalf("expected save to succeed under best-effort policy despite chown failure, err: %v", res.Err)
	}
	if fs.chownCalls != 1 {
		t.Fatalf("expected 1 chown attempt when UID/GID differed, got %d", fs.chownCalls)
	}
	if len(res.Warnings) == 0 {
		t.Errorf("expected warning about failed chown under best-effort, got 0 warnings")
	}

	updated, err := fs.ReadFile(dest)
	if err != nil || string(updated) != string(newContent) {
		t.Errorf("expected destination to be updated, got: %s (err: %v)", string(updated), err)
	}
}

func TestMetadata_BestEffort_ChmodFailureWarnsAndSaves(t *testing.T) {
	dest := "/etc/fstab"
	fs := &mockFS{
		mfs: fstest.MapFS{
			"etc/fstab": {Data: []byte("LABEL=root / ext4 defaults 0 1\n"), Mode: 0640},
		},
		faults: map[string]error{
			"destination.temp.chmod": errors.New("chmod failed"),
		},
	}

	res := SaveAndVersion(config.Config{FilePath: dest}, []byte("new content"), fs)
	if !res.Saved || res.Err != nil {
		t.Fatalf("expected save to succeed under default best-effort policy, got %+v", res)
	}
	if len(res.Warnings) == 0 {
		t.Fatalf("expected warning on chmod failure")
	}
}

func TestMetadata_NonePolicySkipsPreservation(t *testing.T) {
	dest := "/etc/fstab"
	fs := &chownCountingFS{
		mockFS: &mockFS{
			mfs: fstest.MapFS{
				"etc/fstab": {Data: []byte("orig"), Mode: 0644},
			},
			uids: map[string]int{"etc/fstab": 1000},
			gids: map[string]int{"etc/fstab": 1000},
			xattrs: map[string]map[string][]byte{
				"etc/fstab": {"user.keep": []byte("yes")},
			},
		},
	}

	res := SaveAndVersion(config.Config{FilePath: dest, MetadataPolicy: config.MetadataPolicyNone}, []byte("new"), fs)
	if !res.Saved || res.Err != nil {
		t.Fatalf("expected save to succeed under none policy, got %+v", res)
	}
	if fs.chownCalls != 0 {
		t.Fatalf("expected 0 chown calls under none policy, got %d", fs.chownCalls)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("expected no metadata warnings under none policy, got %v", res.Warnings)
	}
	info, err := fs.Stat(dest)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("expected default temp mode 0600 under none policy, got %v %v", info, err)
	}
}

func TestMetadata_RetiredPoliciesRejected(t *testing.T) {
	dest := "/etc/fstab"
	for _, pol := range []config.MetadataPolicy{"strict", "supported"} {
		fs := &mockFS{
			mfs: fstest.MapFS{"etc/fstab": {Data: []byte("orig"), Mode: 0644}},
		}
		res := SaveAndVersion(config.Config{FilePath: dest, MetadataPolicy: pol}, []byte("new"), fs)
		if res.Saved || res.Err == nil {
			t.Fatalf("retired policy %q was accepted: %+v", pol, res)
		}
	}
}

func TestMetadata_PreservesSafeXattrsSkipsIntegrityAndKeepsInherited(t *testing.T) {
	dest := "/etc/fstab"
	fs := &mockFS{
		mfs: fstest.MapFS{
			"etc/fstab":            {Data: []byte("orig"), Mode: os.FileMode(0640) | os.ModeSetgid | os.ModeSticky},
			"etc/vifstab-tmp-mock": {Data: []byte{}, Mode: 0600},
		},
		xattrs: map[string]map[string][]byte{
			"etc/fstab": {
				"system.posix_acl_access": {0x02, 0x00, 0x00, 0x00},
				"security.selinux":        []byte("system_u:object_r:etc_t:s0\x00"),
				"security.ima":            []byte("stale-digest"),
				"security.evm":            []byte("stale-evm"),
				"security.capability":     []byte("cap"),
				"security.fsverity":       []byte("verity"),
				"user.empty":              {},
			},
			"etc/vifstab-tmp-mock": {
				"security.inherited_label": []byte("inherited"),
			},
		},
	}

	res := SaveAndVersion(config.Config{FilePath: dest, BackupDir: "/backup"}, []byte("new"), fs)
	if !res.Saved || !res.Versioned || res.Err != nil {
		t.Fatalf("expected save and version, got %+v", res)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", res.Warnings)
	}
	if val, err := fs.Getxattr(dest, "security.selinux"); err != nil || string(val) != "system_u:object_r:etc_t:s0\x00" {
		t.Fatalf("selinux xattr not preserved: %q %v", val, err)
	}
	if val, err := fs.Getxattr(dest, "user.empty"); err != nil || len(val) != 0 {
		t.Fatalf("empty xattr not preserved: %q %v", val, err)
	}
	if _, err := fs.Getxattr(dest, "security.ima"); !os.IsNotExist(err) {
		t.Fatalf("content-bound security.ima should not be copied, err=%v", err)
	}
	if _, err := fs.Getxattr(dest, "security.evm"); !os.IsNotExist(err) {
		t.Fatalf("content-bound security.evm should not be copied, err=%v", err)
	}
	if _, err := fs.Getxattr(dest, "security.capability"); !os.IsNotExist(err) {
		t.Fatalf("security.capability should not be copied, err=%v", err)
	}
	if val, err := fs.Getxattr(dest, "security.inherited_label"); err != nil || string(val) != "inherited" {
		t.Fatalf("inherited security label was stripped: %q %v", val, err)
	}
}

func TestMetadata_UnsupportedSilentAndRealErrorsWarn(t *testing.T) {
	dest := "/etc/fstab"

	t.Run("ENOTSUP on listxattr/setxattr does not emit repetitive warnings", func(t *testing.T) {
		fsList := &mockFS{
			mfs:    fstest.MapFS{"etc/fstab": {Data: []byte("orig"), Mode: 0644}},
			faults: map[string]error{"destination.listxattr": syscall.ENOTSUP},
		}
		res := SaveAndVersion(config.Config{FilePath: dest}, []byte("new"), fsList)
		if !res.Saved || res.Err != nil || len(res.Warnings) != 0 {
			t.Fatalf("expected silent ENOTSUP under best-effort, got %+v", res)
		}

		fsSet := &mockFS{
			mfs:    fstest.MapFS{"etc/fstab": {Data: []byte("orig"), Mode: 0644}},
			xattrs: map[string]map[string][]byte{"etc/fstab": {"user.test": []byte("v")}},
			faults: map[string]error{"destination.setxattr": syscall.EOPNOTSUPP},
		}
		resSet := SaveAndVersion(config.Config{FilePath: dest}, []byte("new"), fsSet)
		if !resSet.Saved || resSet.Err != nil || len(resSet.Warnings) != 0 {
			t.Fatalf("expected silent EOPNOTSUPP on setxattr under best-effort, got %+v", resSet)
		}
	})

	t.Run("listxattr EIO and getxattr/setxattr errors emit warnings", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			faults map[string]error
			xattrs map[string]map[string][]byte
		}{
			{"listxattr EIO", map[string]error{"destination.listxattr": syscall.EIO}, nil},
			{"getxattr ENODATA", map[string]error{"destination.getxattr": syscall.ENODATA}, map[string]map[string][]byte{"etc/fstab": {"user.test": []byte("v")}}},
			{"setxattr EIO", map[string]error{"destination.setxattr": syscall.EIO}, map[string]map[string][]byte{"etc/fstab": {"user.test": []byte("v")}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				fs := &mockFS{
					mfs:    fstest.MapFS{"etc/fstab": {Data: []byte("orig"), Mode: 0644}},
					xattrs: tc.xattrs,
					faults: tc.faults,
				}
				res := SaveAndVersion(config.Config{FilePath: dest}, []byte("new"), fs)
				if !res.Saved || res.Err != nil || len(res.Warnings) == 0 {
					t.Fatalf("expected save + warning on %s, got %+v", tc.name, res)
				}
			})
		}
	})
}

type noUIDFS struct{ *mockFS }

func (f *noUIDFS) Stat(name string) (os.FileInfo, error) {
	info, err := f.mockFS.Stat(name)
	if err != nil {
		return nil, err
	}
	d := info.(dummyFileInfo)
	d.hasUID = false
	return d, nil
}
func (f *noUIDFS) Lstat(name string) (os.FileInfo, error) { return f.Stat(name) }

func TestMetadata_UnavailableUIDDoesNotWarn(t *testing.T) {
	fs := &noUIDFS{mockFS: &mockFS{mfs: fstest.MapFS{"etc/fstab": {Data: []byte("orig"), Mode: 0644}}}}
	res := SaveAndVersion(config.Config{FilePath: "/etc/fstab"}, []byte("new"), fs)
	if !res.Saved || res.Err != nil || len(res.Warnings) != 0 {
		t.Fatalf("expected no warning when UID/GID is unobservable, got %+v", res)
	}
}

type dropSpecialBitsTempFile struct {
	TempFile
}

func (f *dropSpecialBitsTempFile) Chmod(mode os.FileMode) error {
	return f.TempFile.Chmod(mode & os.ModePerm) // silently drop setuid/setgid/sticky
}
func (f *dropSpecialBitsTempFile) Chown(uid, gid int) error {
	if c, ok := f.TempFile.(TempFileChowner); ok {
		return c.Chown(uid, gid)
	}
	return nil
}

type dropSpecialBitsFS struct{ *mockFS }

func (f *dropSpecialBitsFS) CreateTemp(dir, pattern string) (TempFile, error) {
	tf, err := f.mockFS.CreateTemp(dir, pattern)
	if err != nil {
		return nil, err
	}
	return &dropSpecialBitsTempFile{TempFile: tf}, nil
}

func TestMetadata_ReverificationWarnsOnDroppedSpecialBits(t *testing.T) {
	dest := "/etc/fstab"
	fs := &dropSpecialBitsFS{mockFS: &mockFS{
		mfs: fstest.MapFS{"etc/fstab": {Data: []byte("orig"), Mode: 0640 | os.ModeSetgid}},
	}}
	res := SaveAndVersion(config.Config{FilePath: dest, BackupDir: "/backup"}, []byte("new"), fs)
	if !res.Saved || !res.Versioned || res.Err != nil {
		t.Fatalf("expected best-effort save to succeed with warning, got %+v", res)
	}
	if len(res.Warnings) == 0 || !bytes.Contains([]byte(res.Warnings[0]), []byte("special mode bits dropped")) {
		t.Fatalf("expected warning about dropped special bits, got %v", res.Warnings)
	}
}

func TestMetadata_RealFS_Linux(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "fstab.real")
	link := filepath.Join(dir, "fstab")
	backupDir := filepath.Join(dir, "backup")

	if err := os.WriteFile(target, []byte("UUID=11111111-2222-4333-8444-555555555555 / ext4 defaults 0 1\n"), 0640); err != nil {
		t.Fatal(err)
	}
	wantMode := os.FileMode(0640) | os.ModeSticky
	if err := os.Chmod(target, wantMode); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	xattrSupported := true
	if err := osSetxattr(target, "user.vifstab_test", []byte("ok")); err != nil {
		if isXattrUnsupported(err) {
			xattrSupported = false
		}
	}

	cfg := config.Config{
		FilePath:  link,
		BackupDir: backupDir,
	}
	res := SaveAndVersion(cfg, []byte("UUID=11111111-2222-4333-8444-555555555555 / ext4 defaults,noatime 0 1\n"), DefaultFS)
	if !res.Saved || !res.Versioned || res.Err != nil {
		t.Fatalf("real FS save failed: %+v", res)
	}

	linfo, err := os.Lstat(link)
	if err != nil || linfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink was replaced by regular file: %v %v", linfo, err)
	}

	tinfo, err := os.Stat(target)
	if err != nil || tinfo.Mode() != wantMode {
		t.Fatalf("target mode = %v, want %v (err=%v)", tinfo.Mode(), wantMode, err)
	}

	if xattrSupported {
		val, err := osGetxattr(target, "user.vifstab_test")
		if err != nil || string(val) != "ok" {
			t.Fatalf("xattr not preserved on real FS: val=%q err=%v", val, err)
		}
	}
}

// TestMetadata_RealOS_Docker runs basic real mode/chown/ACL/xattr checks inside
// disposable Linux Docker CI when VIFSTAB_OS_METADATA_TEST=1 is explicitly set.
func TestMetadata_RealOS_Docker(t *testing.T) {
	if os.Getenv("VIFSTAB_OS_METADATA_TEST") != "1" {
		t.Skip("set VIFSTAB_OS_METADATA_TEST=1 inside disposable Linux container to run")
	}
	dir := os.Getenv("VIFSTAB_OS_METADATA_DIR")
	if dir == "" {
		dir = t.TempDir()
	}
	target := filepath.Join(dir, "fstab")
	if err := os.WriteFile(target, []byte("# initial\n"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0640); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		if err := os.Chown(target, 65532, 65532); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := exec.LookPath("setfacl"); err == nil {
		if out, err := exec.Command("setfacl", "-m", "u:65532:r--", target).CombinedOutput(); err != nil {
			t.Skipf("setfacl unavailable on filesystem: %v (%s)", err, out)
		}
	}
	if err := osSetxattr(target, "user.vifstab_docker", []byte("preserved")); err != nil {
		t.Skipf("xattr unavailable on filesystem: %v", err)
	}

	res := SaveAndVersion(config.Config{FilePath: target}, []byte("# updated\n"), DefaultFS)
	if !res.Saved || res.Err != nil {
		t.Fatalf("SaveAndVersion failed: %+v (warnings=%v)", res, res.Warnings)
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("mode = %v %v, want 0640", info, err)
	}
	if os.Geteuid() == 0 {
		uid, gid, ok := extractUIDGID(info)
		if !ok || uid != 65532 || gid != 65532 {
			t.Fatalf("ownership = %d:%d (ok=%v), want 65532:65532", uid, gid, ok)
		}
	}
	aclVal, err := osGetxattr(target, "system.posix_acl_access")
	if err != nil || len(aclVal) == 0 {
		t.Fatalf("POSIX ACL xattr lost: %v", err)
	}
	userVal, err := osGetxattr(target, "user.vifstab_docker")
	if err != nil || string(userVal) != "preserved" {
		t.Fatalf("user xattr lost: %q %v", userVal, err)
	}
}
