package builtin

import (
	"context"
	"strings"
	"testing"

	"github.com/arran4/vifstab/internal/rules"
)

type stubESPAPI struct {
	stubMountDriftAPI
	files map[string]rules.FileExistsResult
}

func (s *stubESPAPI) CheckFileExists(p string) rules.FileExistsResult {
	if res, ok := s.files[p]; ok {
		return res
	}
	return rules.FileDoesNotExist
}

func TestESPPermissions_DisabledWithoutOptIn(t *testing.T) {
	rule := &ESPPermissionsRule{}
	api := &stubESPAPI{
		stubMountDriftAPI: stubMountDriftAPI{
			inv: rules.BlockDeviceInventory{
				Available: true,
				Devices: []rules.BlockDevice{{
					Path:     "/dev/nvme0n1p1",
					UUID:     "8F53-C3B9",
					FSType:   "vfat",
					PartType: espPartitionTypeGUID,
				}},
			},
			mounts: []rules.MountInfoEntry{{
				MountPoint:   "/efi",
				MountSource:  "/dev/nvme0n1p1",
				Root:         "/",
				FSType:       "vfat",
				MountOptions: []string{"rw"},
				SuperOptions: []string{"fmask=0022", "dmask=0022"},
			}},
		},
		files: map[string]rules.FileExistsResult{
			"/efi/loader/random-seed": rules.FileExists,
		},
	}
	entry := &rules.FstabEntry{
		RawLine: "UUID=8F53-C3B9 /efi vfat defaults 1 2",
		Fields:  []string{"UUID=8F53-C3B9", "/efi", "vfat", "defaults", "1", "2"},
	}

	issues, err := rule.Validate(context.Background(), api, entry)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 0 {
		t.Fatalf("expected 0 issues without opt-in, got %+v", issues)
	}
}

func TestESPPermissions_BootctlRandomSeedScenario(t *testing.T) {
	rule := &ESPPermissionsRule{}
	api := &stubESPAPI{
		stubMountDriftAPI: stubMountDriftAPI{
			inv: rules.BlockDeviceInventory{
				Available: true,
				Devices: []rules.BlockDevice{{
					Path:     "/dev/nvme0n1p1",
					UUID:     "8F53-C3B9",
					FSType:   "vfat",
					PartType: espPartitionTypeGUID,
				}},
			},
			mounts: []rules.MountInfoEntry{{
				MountPoint:   "/efi",
				MountSource:  "/dev/nvme0n1p1",
				Root:         "/",
				FSType:       "vfat",
				MountOptions: []string{"rw", "relatime"},
				SuperOptions: []string{"fmask=0022", "dmask=0022"},
			}},
		},
		files: map[string]rules.FileExistsResult{
			"/efi/loader/random-seed": rules.FileExists,
		},
	}
	entry := &rules.FstabEntry{
		RawLine: "UUID=8F53-C3B9 /efi vfat defaults 1 2",
		Fields:  []string{"UUID=8F53-C3B9", "/efi", "vfat", "defaults", "1", "2"},
	}

	issues, err := rule.Validate(rules.WithLiveMountChecks(context.Background()), api, entry)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 1 || issues[0].Level != rules.IssueLevelSecurity {
		t.Fatalf("expected 1 security issue, got %+v", issues)
	}
	msg := issues[0].Message
	for _, want := range []string{"0022", "/efi/loader/random-seed", "umask=0077"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message missing %q: %s", want, msg)
		}
	}
}

func TestESPPermissions_EquivalentRestrictiveMasks(t *testing.T) {
	rule := &ESPPermissionsRule{}
	for _, liveOpts := range [][]string{
		{"umask=0077"},
		{"fmask=0077", "dmask=0077"},
		{"fmask=0177", "dmask=0077"},
	} {
		api := &stubESPAPI{
			stubMountDriftAPI: stubMountDriftAPI{
				mounts: []rules.MountInfoEntry{{
					MountPoint:   "/efi",
					MountSource:  "/dev/nvme0n1p1",
					Root:         "/",
					FSType:       "vfat",
					SuperOptions: liveOpts,
				}},
			},
			files: map[string]rules.FileExistsResult{
				"/efi/loader/random-seed": rules.FileExists,
			},
		}
		entry := &rules.FstabEntry{
			RawLine: "/dev/nvme0n1p1 /efi vfat defaults,fmask=0177,dmask=0077 1 2",
			Fields:  []string{"/dev/nvme0n1p1", "/efi", "vfat", "defaults,fmask=0177,dmask=0077", "1", "2"},
		}
		issues, err := rule.Validate(rules.WithLiveMountChecks(context.Background()), api, entry)
		if err != nil {
			t.Fatalf("opts=%v unexpected error: %v", liveOpts, err)
		}
		if len(issues) != 0 {
			t.Fatalf("opts=%v expected 0 issues, got %+v", liveOpts, issues)
		}
	}
}

func TestESPPermissions_ScopeAndUnknownStates(t *testing.T) {
	rule := &ESPPermissionsRule{}
	ctx := rules.WithLiveMountChecks(context.Background())

	// 1. Non-ESP FAT mount at /mnt/usb without ESP PartType -> ignored
	usbAPI := &stubESPAPI{
		stubMountDriftAPI: stubMountDriftAPI{
			inv: rules.BlockDeviceInventory{
				Available: true,
				Devices:   []rules.BlockDevice{{Path: "/dev/sdb1", FSType: "vfat", PartType: "ebd0a0a2-b9e5-4433-87c0-68b6b72699c7"}},
			},
			mounts: []rules.MountInfoEntry{{
				MountPoint:   "/mnt/usb",
				MountSource:  "/dev/sdb1",
				Root:         "/",
				FSType:       "vfat",
				SuperOptions: []string{"fmask=0022", "dmask=0022"},
			}},
		},
	}
	usbEntry := &rules.FstabEntry{
		RawLine: "/dev/sdb1 /mnt/usb vfat defaults 0 0",
		Fields:  []string{"/dev/sdb1", "/mnt/usb", "vfat", "defaults", "0", "0"},
	}
	if issues, err := rule.Validate(ctx, usbAPI, usbEntry); err != nil || len(issues) != 0 {
		t.Fatalf("non-ESP /mnt/usb: got %+v, err=%v", issues, err)
	}

	// 2. GPT ESP mounted at custom mountpoint -> checked and caught
	customESPAPI := &stubESPAPI{
		stubMountDriftAPI: stubMountDriftAPI{
			inv: rules.BlockDeviceInventory{
				Available: true,
				Devices:   []rules.BlockDevice{{Path: "/dev/nvme0n1p1", FSType: "vfat", PartType: espPartitionTypeGUID}},
			},
			mounts: []rules.MountInfoEntry{{
				MountPoint:   "/boot/custom-esp",
				MountSource:  "/dev/nvme0n1p1",
				Root:         "/",
				FSType:       "vfat",
				SuperOptions: []string{"fmask=0022", "dmask=0022"},
			}},
		},
	}
	customEntry := &rules.FstabEntry{
		RawLine: "/dev/nvme0n1p1 /boot/custom-esp vfat defaults 1 2",
		Fields:  []string{"/dev/nvme0n1p1", "/boot/custom-esp", "vfat", "defaults", "1", "2"},
	}
	issues, err := rule.Validate(ctx, customESPAPI, customEntry)
	if err != nil || len(issues) != 1 || issues[0].Level != rules.IssueLevelWarning {
		t.Fatalf("custom GPT ESP without confirmed secrets: got %+v, err=%v", issues, err)
	}

	// 3. PermissionDenied reading sensitive artifact does NOT falsely escalate to Security
	permDeniedAPI := &stubESPAPI{
		stubMountDriftAPI: stubMountDriftAPI{
			mounts: []rules.MountInfoEntry{{
				MountPoint:   "/efi",
				MountSource:  "/dev/sda1",
				Root:         "/",
				FSType:       "vfat",
				SuperOptions: []string{"fmask=0022", "dmask=0022"},
			}},
		},
		files: map[string]rules.FileExistsResult{
			"/efi/loader/random-seed": rules.FilePermissionDenied,
		},
	}
	permEntry := &rules.FstabEntry{
		RawLine: "/dev/sda1 /efi vfat defaults 1 2",
		Fields:  []string{"/dev/sda1", "/efi", "vfat", "defaults", "1", "2"},
	}
	issues, err = rule.Validate(ctx, permDeniedAPI, permEntry)
	if err != nil || len(issues) != 1 || issues[0].Level != rules.IssueLevelWarning {
		t.Fatalf("permission denied probing secret should remain Warning: got %+v, err=%v", issues, err)
	}

	// 4. Unmounted ESP with permissive fstab options emits Warning and does NOT probe mountpoint files
	unmountedAPI := &stubESPAPI{
		stubMountDriftAPI: stubMountDriftAPI{mounts: nil},
		files: map[string]rules.FileExistsResult{
			"/efi/loader/random-seed": rules.FileExists,
		},
	}
	issues, err = rule.Validate(ctx, unmountedAPI, permEntry)
	if err != nil || len(issues) != 1 || issues[0].Level != rules.IssueLevelWarning {
		t.Fatalf("unmounted ESP should not probe files or emit Security: got %+v, err=%v", issues, err)
	}

	// 5. Malformed mask -> unknown -> 0 issues
	badMaskAPI := &stubESPAPI{}
	badEntry := &rules.FstabEntry{
		RawLine: "/dev/sda1 /efi vfat umask=9999 1 2",
		Fields:  []string{"/dev/sda1", "/efi", "vfat", "umask=9999", "1", "2"},
	}
	if issues, err := rule.Validate(ctx, badMaskAPI, badEntry); err != nil || len(issues) != 0 {
		t.Fatalf("malformed mask: got %+v, err=%v", issues, err)
	}
}
