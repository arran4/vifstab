package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/diskfs/go-diskfs"
	"github.com/diskfs/go-diskfs/backend/file"
	"github.com/diskfs/go-diskfs/partition/gpt"
	"github.com/diskfs/go-diskfs/partition/mbr"
	"golang.org/x/tools/txtar"
)

type diagramPartitionSpec struct {
	Start int64  `json:"start"`
	Size  int64  `json:"size"`
	Type  string `json:"type"`
	Name  string `json:"name,omitempty"`
}

type diagramImageSpec struct {
	DiskSize   int64                  `json:"disk_size"`
	SectorSize int                    `json:"sector_size,omitempty"`
	TableType  string                 `json:"table_type"` // "gpt", "mbr", "raw"
	Partitions []diagramPartitionSpec `json:"partitions,omitempty"`
}

func buildRealDiskImage(t *testing.T, path string, spec diagramImageSpec) {
	t.Helper()
	sector := spec.SectorSize
	if sector == 0 {
		sector = 512
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(spec.DiskSize); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if spec.TableType == "raw" {
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		return
	}

	d, err := diskfs.OpenBackend(file.New(f, false))
	if err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	switch spec.TableType {
	case "gpt":
		table := &gpt.Table{
			LogicalSectorSize:  sector,
			PhysicalSectorSize: sector,
		}
		for i, p := range spec.Partitions {
			startLBA := uint64(p.Start / int64(sector))
			endLBA := startLBA + uint64(p.Size/int64(sector)) - 1
			ptype := gpt.LinuxFilesystem
			switch strings.ToLower(p.Type) {
			case "esp", "c12a7328-f81f-11d2-ba4b-00a0c93ec93b":
				ptype = gpt.EFISystemPartition
			case "linux", "0fc63daf-8483-4772-8e79-3d69d8477de4":
				ptype = gpt.LinuxFilesystem
			default:
				if p.Type != "" {
					ptype = gpt.Type(strings.ToUpper(p.Type))
				}
			}
			table.Partitions = append(table.Partitions, &gpt.Partition{
				Index: i + 1,
				Start: startLBA,
				End:   endLBA,
				Size:  uint64(p.Size),
				Type:  ptype,
				Name:  p.Name,
			})
		}
		if err := d.Partition(table); err != nil {
			_ = d.Close()
			t.Fatalf("partition gpt: %v", err)
		}
	case "mbr":
		table := &mbr.Table{
			LogicalSectorSize:  sector,
			PhysicalSectorSize: sector,
		}
		for _, p := range spec.Partitions {
			mtype := mbr.Linux
			switch strings.ToLower(p.Type) {
			case "0x82", "swap":
				mtype = mbr.LinuxSwap
			case "0x83", "linux":
				mtype = mbr.Linux
			case "0x0c", "fat32":
				mtype = mbr.Fat32LBA
			}
			table.Partitions = append(table.Partitions, &mbr.Partition{
				Start: uint32(p.Start / int64(sector)),
				Size:  uint32(p.Size / int64(sector)),
				Type:  mtype,
			})
		}
		if err := d.Partition(table); err != nil {
			_ = d.Close()
			t.Fatalf("partition mbr: %v", err)
		}
	default:
		_ = d.Close()
		t.Fatalf("unsupported table_type %q", spec.TableType)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDiagramRealImageE2E(t *testing.T) {
	binDir := t.TempDir()
	binary := filepath.Join(binDir, "vifstab")
	build := exec.Command("go", "build", "-o", binary, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build vifstab: %v\n%s", err, out)
	}

	fixtures, err := filepath.Glob("testdata/diagram_e2e/*.txtar")
	if err != nil || len(fixtures) == 0 {
		t.Fatalf("diagram_e2e fixtures: %v", err)
	}

	for _, fixturePath := range fixtures {
		t.Run(filepath.Base(fixturePath), func(t *testing.T) {
			ar, err := txtar.ParseFile(fixturePath)
			if err != nil {
				t.Fatal(err)
			}
			sections := map[string][]byte{}
			for _, f := range ar.Files {
				if _, dup := sections[f.Name]; dup {
					t.Fatalf("duplicate section %q", f.Name)
				}
				sections[f.Name] = f.Data
			}

			var spec diagramImageSpec
			if err := json.Unmarshal(sections["IMAGE.json"], &spec); err != nil {
				t.Fatalf("IMAGE.json: %v", err)
			}

			wantStatus := 0
			if rawStatus, ok := sections["STATUS"]; ok {
				wantStatus, err = strconv.Atoi(strings.TrimSpace(string(rawStatus)))
				if err != nil {
					t.Fatalf("STATUS: %v", err)
				}
			}
			wantStdout := string(sections["STDOUT.txt"])
			wantStderr := string(sections["STDERR.txt"])

			dir := t.TempDir()
			imgPath := filepath.Join(dir, "disk.img")
			buildRealDiskImage(t, imgPath, spec)

			beforeBytes, err := os.ReadFile(imgPath)
			if err != nil {
				t.Fatal(err)
			}
			beforeSum := sha256.Sum256(beforeBytes)
			beforeInfo, err := os.Stat(imgPath)
			if err != nil {
				t.Fatal(err)
			}

			cmd := exec.Command(binary, "diagram", imgPath)
			cmd.Dir = dir
			cmd.Env = []string{"LC_ALL=C", "HOME=", "XDG_CACHE_HOME=", "PATH="}
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr

			status := 0
			if err := cmd.Run(); err != nil {
				var exit *exec.ExitError
				if !errors.As(err, &exit) {
					t.Fatal(err)
				}
				status = exit.ExitCode()
			}

			gotStderr := strings.ReplaceAll(stderr.String(), imgPath, "<IMAGE>")
			if status != wantStatus || stdout.String() != wantStdout || gotStderr != wantStderr {
				t.Fatalf("status=%d want=%d\nstdout:\n%q\nwant:\n%q\nstderr:\n%q\nwant:\n%q",
					status, wantStatus, stdout.String(), wantStdout, gotStderr, wantStderr)
			}

			afterBytes, err := os.ReadFile(imgPath)
			if err != nil {
				t.Fatal(err)
			}
			afterSum := sha256.Sum256(afterBytes)
			afterInfo, err := os.Stat(imgPath)
			if err != nil {
				t.Fatal(err)
			}
			if beforeSum != afterSum {
				t.Fatal("diagram modified disk image contents")
			}
			if !os.SameFile(beforeInfo, afterInfo) || beforeInfo.Mode() != afterInfo.Mode() || !beforeInfo.ModTime().Equal(afterInfo.ModTime()) {
				t.Fatal("diagram modified disk image file metadata")
			}
			if bs, ok := beforeInfo.Sys().(*syscall.Stat_t); ok {
				if as, ok := afterInfo.Sys().(*syscall.Stat_t); !ok || bs.Ino != as.Ino {
					t.Fatal("disk image inode changed")
				}
			}
		})
	}
}
