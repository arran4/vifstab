package builtin_test

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/arran4/vifstab/internal/rules"
	_ "github.com/arran4/vifstab/internal/rules/builtin"
)

func TestSourceFormatRangeBoundaries(t *testing.T) {
	cache := rules.NewCache()
	cache.Set("proc_filesystems", map[string]bool{
		"btrfs": true, "udf": true, "jfs": true, "fuse": true,
	})
	cache.Set("proc_version", "Linux version 6.12.0")
	api := rules.NewCacheFS(cache, fstest.MapFS{
		"dev/fixture": {Mode: 0600},
		"mnt/fixture": {Mode: 0755},
	})

	cases := []struct {
		name      string
		line      string
		wantError bool
	}{
		{"btrfs subvolid max uint64", "/dev/fixture /mnt/fixture btrfs subvolid=18446744073709551615 0 0", false},
		{"btrfs subvolid negative", "/dev/fixture /mnt/fixture btrfs subvolid=-1 0 0", true},
		{"btrfs commit negative", "/dev/fixture /mnt/fixture btrfs commit=-1 0 0", true},
		{"udf uid forget enum", "/dev/fixture /mnt/fixture udf uid=forget,gid=forget 0 0", false},
		{"udf uid sentinel rejected", "/dev/fixture /mnt/fixture udf uid=4294967295 0 0", true},
		{"jfs resize uint64", "/dev/fixture /mnt/fixture jfs remount,resize=18446744073709551615 0 0", false},
		{"jfs resize negative", "/dev/fixture /mnt/fixture jfs remount,resize=-5 0 0", true},
		{"gocryptfs sentinel rejected", "/dev/fixture /mnt/fixture gocryptfs force_owner=4294967295:0 0 0", true},
		{"fuse rootmode with dir type bits", "/dev/fixture /mnt/fixture fuse rootmode=040755 0 0", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entry := &rules.FstabEntry{RawLine: tc.line, LineNum: 1, Fields: strings.Fields(tc.line)}
			var issues []rules.ValidationIssue
			for _, r := range rules.GetAllRules() {
				got, err := r.Validate(context.Background(), api, entry)
				if err != nil {
					t.Fatal(err)
				}
				issues = append(issues, got...)
			}
			hasErr := false
			for _, iss := range issues {
				if iss.Level == rules.IssueLevelError {
					hasErr = true
				}
			}
			if hasErr != tc.wantError {
				t.Fatalf("hasErr=%v want=%v issues=%+v", hasErr, tc.wantError, issues)
			}
		})
	}
}
