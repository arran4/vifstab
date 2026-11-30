package uefi

import (
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/arran4/vifstab/internal/rules"
)

func TestIndependentUEFIObservations(t *testing.T) {
	for _, role := range []struct {
		name, partType, want string
	}{
		{"missing", "", "unknown"},
		{"malformed", "c12a7328-f81f-11d2-ba4b-00a0c93ec93z", "unknown"},
		{"esp", "C12A7328-F81F-11D2-BA4B-00A0C93EC93B", "EFI System Partition"},
		{"other", "0fc63daf-8483-4772-8e79-3d69d8477de4", "Not ESP"},
	} {
		for _, typ := range []struct {
			name, value string
			known, fat  bool
		}{
			{"missing", "", false, false},
			{"fat", "vfat", true, true},
			{"nonfat", "ext4", true, false},
		} {
			for _, tree := range []struct {
				name    string
				mounted bool
				err     error
				want    string
			}{
				{"unmounted", false, nil, "unknown"},
				{"present", true, nil, "present"},
				{"absent", true, fs.ErrNotExist, "absent"},
				{"denied", true, fs.ErrPermission, "unknown"},
				{"io-error", true, errors.New("fixture I/O error"), "unknown"},
			} {
				t.Run(role.name+"/"+typ.name+"/"+tree.name, func(t *testing.T) {
					dev := rules.BlockDevice{Path: "/dev/fixture", PartType: role.partType, FSType: typ.value}
					if tree.mounted {
						dev.MountPoints = []string{"/efi"}
					} else {
						dev.MountPoints = []string{"/other"}
					}
					var probes int
					provider := mockEFIProv{statFunc: func(path string) (fs.FileInfo, error) {
						switch path {
						case "/sys/firmware/efi":
							return mockFileInfo{}, nil
						case "/efi/EFI":
							probes++
							if !tree.mounted {
								t.Fatal("probed unrelated mount")
							}
							return mockFileInfo{}, tree.err
						default:
							t.Fatalf("unexpected stat %q", path)
							return nil, fs.ErrNotExist
						}
					}}
					info, err := Analyze(mockAPI{devices: []rules.BlockDevice{dev}}, provider, dev.Path, "/efi")
					if err != nil || info == nil {
						t.Fatalf("Analyze: %v, %v", info, err)
					}
					if (info.IsFAT != nil) != typ.known || (info.IsFAT != nil && *info.IsFAT != typ.fat) {
						t.Fatalf("filesystem observation: %v", info.IsFAT)
					}
					report := FormatReport(info, dev.Path)
					if !strings.Contains(report, "  GPT role: "+role.want+"\n") || !strings.Contains(report, "  EFI tree: "+tree.want+"\n") {
						t.Fatalf("unexpected report:\n%s", report)
					}
					if (probes == 1) != tree.mounted {
						t.Fatalf("mount probes: %d", probes)
					}
				})
			}
		}
	}
}

type failedInventoryAPI struct {
	rules.API
	err error
}

func (a failedInventoryAPI) GetBlockDevices() (rules.BlockDeviceInventory, error) {
	return rules.BlockDeviceInventory{}, a.err
}

func TestInventoryFailureIsNotANegativeObservation(t *testing.T) {
	failure := errors.New("fixture inventory failure")
	provider := mockEFIProv{statFunc: func(string) (fs.FileInfo, error) { return mockFileInfo{}, nil }}
	info, err := Analyze(failedInventoryAPI{err: failure}, provider, "/dev/fixture", "/efi")
	if info != nil || !errors.Is(err, failure) {
		t.Fatalf("Analyze = %v, %v", info, err)
	}
}
