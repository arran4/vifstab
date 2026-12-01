package rules

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

func TestParseMountInfo_OctalAndFields(t *testing.T) {
	raw := "" +
		"29 1 259:2 / /efi rw,relatime shared:14 - vfat /dev/nvme0n1p1 rw,fmask=0022,dmask=0022,codepage=437,iocharset=ascii,shortname=mixed,utf8,errors=remount-ro\n" +
		"30 1 8:1 /sub\\040dir /mnt/with\\040space\\011tab\\134slash rw,noexec shared:1 master:2 - ext4 /dev/sda\\0401 rw\n"

	entries, err := ParseMountInfo(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("ParseMountInfo unexpected error: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}

	if entries[0].MountID != 29 || entries[0].ParentID != 1 || entries[0].MajorMinor != "259:2" {
		t.Fatalf("unexpected header fields: %+v", entries[0])
	}
	if entries[0].MountPoint != "/efi" || entries[0].FSType != "vfat" || entries[0].MountSource != "/dev/nvme0n1p1" {
		t.Fatalf("unexpected vfat fields: %+v", entries[0])
	}
	if entries[1].Root != "/sub dir" || entries[1].MountPoint != "/mnt/with space\ttab\\slash" || entries[1].MountSource != "/dev/sda 1" {
		t.Fatalf("unexpected octal decoding: %+v", entries[1])
	}
	if len(entries[1].OptionalFields) != 2 || entries[1].OptionalFields[0] != "shared:1" || entries[1].OptionalFields[1] != "master:2" {
		t.Fatalf("unexpected optional fields: %+v", entries[1].OptionalFields)
	}
}

func TestParseMountInfo_MalformedAndBounded(t *testing.T) {
	for _, bad := range []string{
		"29 1 259:2 / /efi rw shared:1 vfat /dev/sda1 rw\n", // missing '-' separator
		"29 1 259:2 / /efi rw - vfat /dev/sda1\n",           // truncated post-separator fields
		"abc 1 259:2 / /efi rw - ext4 /dev/sda1 rw\n",       // bad mount ID
		"29 1 baddev / /efi rw - ext4 /dev/sda1 rw\n",       // bad major:minor
		strings.Repeat("29 1 8:1 / /mnt rw - ext4 /dev/sda1 rw\n", maxMountInfoLines+1),
	} {
		if _, err := ParseMountInfo(strings.NewReader(bad)); err == nil {
			t.Fatalf("expected ParseMountInfo error for input prefix %q", bad[:min(40, len(bad))])
		}
	}
}

func TestEffectiveFATMasks(t *testing.T) {
	tests := []struct {
		opts         []string
		wantF, wantD uint16
		wantExplicit bool
		wantUID      *int
		wantGID      *int
		wantOK       bool
	}{
		{opts: []string{"defaults"}, wantF: 0o022, wantD: 0o022, wantExplicit: false, wantOK: true},
		{opts: []string{"defaults", "umask=0077"}, wantF: 0o077, wantD: 0o077, wantExplicit: true, wantOK: true},
		{opts: []string{"umask=0022", "fmask=0177", "dmask=0077"}, wantF: 0o177, wantD: 0o077, wantExplicit: true, wantOK: true},
		{opts: []string{"fmask=0022", "dmask=0022", "uid=0", "gid=0"}, wantF: 0o022, wantD: 0o022, wantExplicit: true, wantUID: ptrInt(0), wantGID: ptrInt(0), wantOK: true},
		{opts: []string{"umask=9999"}, wantOK: false},
		{opts: []string{"fmask=1000"}, wantOK: false},
		{opts: []string{"uid=-1"}, wantOK: false},
	}

	for _, tc := range tests {
		f, d, uid, gid, exp, ok := EffectiveFATMasks(tc.opts)
		if ok != tc.wantOK {
			t.Fatalf("opts=%v: got ok=%v, want %v", tc.opts, ok, tc.wantOK)
		}
		if !ok {
			continue
		}
		if f != tc.wantF || d != tc.wantD || exp != tc.wantExplicit {
			t.Fatalf("opts=%v: got f=%04o d=%04o exp=%v, want f=%04o d=%04o exp=%v", tc.opts, f, d, exp, tc.wantF, tc.wantD, tc.wantExplicit)
		}
		if !equalPtrInt(uid, tc.wantUID) || !equalPtrInt(gid, tc.wantGID) {
			t.Fatalf("opts=%v: got uid=%v gid=%v", tc.opts, uid, gid)
		}
	}
}

func TestMountInfoOfflineReplayAndStaticAPI(t *testing.T) {
	if _, err := (StaticAPI{}).GetMountInfo(); !errors.Is(err, ErrStaticObservation) {
		t.Fatalf("StaticAPI.GetMountInfo: got %v, want ErrStaticObservation", err)
	}

	c := NewCacheFS(NewCache(), fstest.MapFS{})
	c.OfflineReplay = true
	if _, err := c.GetMountInfo(); err == nil || !strings.Contains(err.Error(), "offline replay") {
		t.Fatalf("OfflineReplay GetMountInfo: expected offline replay unavailable error without host fallback, got %v", err)
	}

	fsWithMountinfo := fstest.MapFS{
		"proc/self/mountinfo": &fstest.MapFile{
			Data: []byte(fmt.Sprintf("%s\n", "12 1 8:1 / /boot rw,relatime shared:1 - ext4 /dev/sda1 rw")),
		},
	}
	c2 := NewCacheFS(NewCache(), fsWithMountinfo)
	c2.OfflineReplay = true
	got, err := c2.GetMountInfo()
	if err != nil || len(got) != 1 || got[0].MountPoint != "/boot" {
		t.Fatalf("CacheFS fixture GetMountInfo: got %+v, err=%v", got, err)
	}
}

func ptrInt(v int) *int { return &v }

func equalPtrInt(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
