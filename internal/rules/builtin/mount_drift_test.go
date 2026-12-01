package builtin

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/arran4/vifstab/internal/rules"
)

type stubMountDriftAPI struct {
	rules.StaticAPI
	inv       rules.BlockDeviceInventory
	invErr    error
	mounts    []rules.MountInfoEntry
	mountsErr error
}

func (s *stubMountDriftAPI) GetBlockDevices() (rules.BlockDeviceInventory, error) {
	return s.inv, s.invErr
}

func (s *stubMountDriftAPI) ResolveDevicePath(ref string) string {
	if s.inv.Available {
		if d := s.inv.Resolve(ref); d != nil && d.Path != "" {
			return d.Path
		}
	}
	return rules.ResolveDevicePath(ref)
}

func (s *stubMountDriftAPI) GetMountInfo() ([]rules.MountInfoEntry, error) {
	return s.mounts, s.mountsErr
}

func TestMountDrift_DisabledWithoutOptIn(t *testing.T) {
	rule := &MountDriftRule{}
	api := &stubMountDriftAPI{
		inv: rules.BlockDeviceInventory{
			Available: true,
			Devices:   []rules.BlockDevice{{Path: "/dev/nvme0n1p1", UUID: "8F53-C3B9", FSType: "vfat"}},
		},
		mounts: []rules.MountInfoEntry{{
			MountPoint:   "/efi",
			MountSource:  "/dev/nvme0n1p1",
			FSType:       "vfat",
			MountOptions: []string{"rw", "relatime"},
			SuperOptions: []string{"rw", "fmask=0022", "dmask=0022"},
		}},
	}
	entry := &rules.FstabEntry{
		RawLine: "UUID=8F53-C3B9 /efi vfat defaults,umask=0077 1 2",
		Fields:  []string{"UUID=8F53-C3B9", "/efi", "vfat", "defaults,umask=0077", "1", "2"},
	}

	issues, err := rule.Validate(context.Background(), api, entry)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 0 {
		t.Fatalf("expected 0 issues without live-mount opt-in, got %+v", issues)
	}
}

func TestMountDrift_GentooVFATUmaskMismatch(t *testing.T) {
	rule := &MountDriftRule{}
	api := &stubMountDriftAPI{
		inv: rules.BlockDeviceInventory{
			Available: true,
			Devices:   []rules.BlockDevice{{Path: "/dev/nvme0n1p1", UUID: "8F53-C3B9", FSType: "vfat"}},
		},
		mounts: []rules.MountInfoEntry{{
			MountPoint:   "/efi",
			MountSource:  "/dev/nvme0n1p1",
			Root:         "/",
			FSType:       "vfat",
			MountOptions: []string{"rw", "relatime"},
			SuperOptions: []string{"rw", "fmask=0022", "dmask=0022", "codepage=437", "iocharset=ascii", "shortname=mixed", "utf8", "errors=remount-ro"},
		}},
	}
	entry := &rules.FstabEntry{
		RawLine: "UUID=8F53-C3B9 /efi vfat defaults,umask=0077 1 2",
		Fields:  []string{"UUID=8F53-C3B9", "/efi", "vfat", "defaults,umask=0077", "1", "2"},
	}

	issues, err := rule.Validate(rules.WithLiveMountChecks(context.Background()), api, entry)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 1 || issues[0].Level != rules.IssueLevelSecurity {
		t.Fatalf("expected 1 security issue for permissive live VFAT masks, got %+v", issues)
	}
	if !strings.Contains(issues[0].Message, "umask=0077") || !strings.Contains(issues[0].Message, "fmask=0022,dmask=0022") {
		t.Fatalf("diagnostic missing expected details: %s", issues[0].Message)
	}
}

func TestMountDrift_SemanticEquivalenceAndBenignKernelOptions(t *testing.T) {
	rule := &MountDriftRule{}
	api := &stubMountDriftAPI{
		inv: rules.BlockDeviceInventory{
			Available: true,
			Devices:   []rules.BlockDevice{{Path: "/dev/nvme0n1p1", UUID: "8F53-C3B9", FSType: "vfat"}},
		},
		mounts: []rules.MountInfoEntry{{
			MountPoint:   "/efi",
			MountSource:  "/dev/nvme0n1p1",
			Root:         "/",
			FSType:       "vfat",
			MountOptions: []string{"rw", "relatime", "nosuid", "nodev", "noexec"},
			SuperOptions: []string{"rw", "fmask=0077", "dmask=0077", "codepage=437", "iocharset=ascii", "utf8"},
		}},
	}
	entry := &rules.FstabEntry{
		RawLine: "UUID=8F53-C3B9 /efi vfat defaults,umask=0077,nosuid,nodev,noexec 1 2",
		Fields:  []string{"UUID=8F53-C3B9", "/efi", "vfat", "defaults,umask=0077,nosuid,nodev,noexec", "1", "2"},
	}

	issues, err := rule.Validate(rules.WithLiveMountChecks(context.Background()), api, entry)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 0 {
		t.Fatalf("expected 0 issues for equivalent umask/fmask/dmask and benign kernel options, got %+v", issues)
	}
}

func TestMountDrift_SecurityAndOrdinaryFlags(t *testing.T) {
	rule := &MountDriftRule{}
	cases := []struct {
		name      string
		opts      string
		liveOpts  []string
		wantLevel rules.IssueLevel
		wantSub   string
	}{
		{
			name:      "configured ro but live rw",
			opts:      "ro,nosuid",
			liveOpts:  []string{"rw", "nosuid", "relatime"},
			wantLevel: rules.IssueLevelSecurity,
			wantSub:   "configured: ro",
		},
		{
			name:      "configured noexec nodev missing live",
			opts:      "rw,noexec,nodev",
			liveOpts:  []string{"rw", "relatime"},
			wantLevel: rules.IssueLevelSecurity,
			wantSub:   "noexec,nodev",
		},
		{
			name:      "configured rw but live ro (non-security warning)",
			opts:      "rw",
			liveOpts:  []string{"ro", "relatime"},
			wantLevel: rules.IssueLevelWarning,
			wantSub:   "configured: rw",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := &stubMountDriftAPI{
				mounts: []rules.MountInfoEntry{{
					MountPoint:   "/data",
					MountSource:  "/dev/sdb1",
					Root:         "/",
					FSType:       "ext4",
					MountOptions: tc.liveOpts,
				}},
			}
			entry := &rules.FstabEntry{
				RawLine: "/dev/sdb1 /data ext4 " + tc.opts + " 0 2",
				Fields:  []string{"/dev/sdb1", "/data", "ext4", tc.opts, "0", "2"},
			}
			issues, err := rule.Validate(rules.WithLiveMountChecks(context.Background()), api, entry)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(issues) != 1 || issues[0].Level != tc.wantLevel || !strings.Contains(issues[0].Message, tc.wantSub) {
				t.Fatalf("got %+v, want level=%s containing %q", issues, tc.wantLevel, tc.wantSub)
			}
		})
	}
}

func TestMountDrift_ConservativeUnknowns(t *testing.T) {
	rule := &MountDriftRule{}
	ctx := rules.WithCache(rules.WithLiveMountChecks(context.Background()), rules.NewCache())

	// 1. Unmounted target -> 0 issues
	unmountedAPI := &stubMountDriftAPI{mounts: nil}
	entry := &rules.FstabEntry{
		RawLine: "/dev/sdc1 /mnt/backup ext4 ro,noexec 0 2",
		Fields:  []string{"/dev/sdc1", "/mnt/backup", "ext4", "ro,noexec", "0", "2"},
	}
	if issues, err := rule.Validate(ctx, unmountedAPI, entry); err != nil || len(issues) != 0 {
		t.Fatalf("unmounted: got %+v, err=%v", issues, err)
	}

	// 2. Non-root mount Root (container/bind namespace view) -> 0 issues
	bindViewAPI := &stubMountDriftAPI{
		mounts: []rules.MountInfoEntry{{
			MountPoint:   "/mnt/backup",
			MountSource:  "/dev/sdc1",
			Root:         "/container-root",
			FSType:       "ext4",
			MountOptions: []string{"rw"},
		}},
	}
	if issues, err := rule.Validate(rules.WithLiveMountChecks(context.Background()), bindViewAPI, entry); err != nil || len(issues) != 0 {
		t.Fatalf("non-root view: got %+v, err=%v", issues, err)
	}

	// 3. Different correlated source device at mountpoint -> 0 issues
	differentSourceAPI := &stubMountDriftAPI{
		mounts: []rules.MountInfoEntry{{
			MountPoint:   "/mnt/backup",
			MountSource:  "/dev/sdd1",
			Root:         "/",
			FSType:       "ext4",
			MountOptions: []string{"rw"},
		}},
	}
	if issues, err := rule.Validate(rules.WithLiveMountChecks(context.Background()), differentSourceAPI, entry); err != nil || len(issues) != 0 {
		t.Fatalf("different source: got %+v, err=%v", issues, err)
	}

	// 4. Ambiguous contradictory fstab options (ro,rw) -> 0 issues
	ambigAPI := &stubMountDriftAPI{
		mounts: []rules.MountInfoEntry{{
			MountPoint:   "/mnt/backup",
			MountSource:  "/dev/sdc1",
			Root:         "/",
			FSType:       "ext4",
			MountOptions: []string{"rw"},
		}},
	}
	ambigEntry := &rules.FstabEntry{
		RawLine: "/dev/sdc1 /mnt/backup ext4 ro,rw 0 2",
		Fields:  []string{"/dev/sdc1", "/mnt/backup", "ext4", "ro,rw", "0", "2"},
	}
	if issues, err := rule.Validate(rules.WithLiveMountChecks(context.Background()), ambigAPI, ambigEntry); err != nil || len(issues) != 0 {
		t.Fatalf("contradictory options: got %+v, err=%v", issues, err)
	}

	// 5. Permission denied / unavailable mountinfo -> single Info per run
	unavailAPI := &stubMountDriftAPI{mountsErr: errors.New("permission denied")}
	unavailCtx := rules.WithCache(rules.WithLiveMountChecks(context.Background()), rules.NewCache())
	issues1, err := rule.Validate(unavailCtx, unavailAPI, entry)
	if err != nil || len(issues1) != 1 || issues1[0].Level != rules.IssueLevelInfo {
		t.Fatalf("unavailable first entry: got %+v, err=%v", issues1, err)
	}
	issues2, err := rule.Validate(unavailCtx, unavailAPI, entry)
	if err != nil || len(issues2) != 0 {
		t.Fatalf("unavailable second entry should be deduplicated, got %+v, err=%v", issues2, err)
	}
}

func TestMountDrift_StaticAndSnapshotIsolation(t *testing.T) {
	rule := &MountDriftRule{}
	entry := &rules.FstabEntry{
		RawLine: "/dev/sda1 /efi vfat defaults,umask=0077 1 2",
		Fields:  []string{"/dev/sda1", "/efi", "vfat", "defaults,umask=0077", "1", "2"},
	}

	// StaticAPI must never emit live drift or error.
	if issues, err := rule.Validate(rules.WithLiveMountChecks(context.Background()), rules.StaticAPI{}, entry); err != nil || len(issues) != 0 {
		t.Fatalf("StaticAPI should produce 0 issues, got %+v, err=%v", issues, err)
	}

	// OfflineReplay CacheFS with no mountinfo fixture stays Info/unknown without host access.
	c := rules.NewCacheFS(rules.NewCache(), fstest.MapFS{})
	c.OfflineReplay = true
	issues, err := rule.Validate(rules.WithCache(rules.WithLiveMountChecks(context.Background()), c.Cache), c, entry)
	if err != nil || len(issues) != 1 || issues[0].Level != rules.IssueLevelInfo {
		t.Fatalf("OfflineReplay missing mountinfo: got %+v, err=%v", issues, err)
	}
}
