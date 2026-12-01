package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRootAndFlagRoutingDirect(t *testing.T) {
	t.Run("flag and operand routing errors", func(t *testing.T) {
		cases := []struct {
			name       string
			args       []string
			wantStatus int
			wantStderr string
		}{
			{"diagram-extra", []string{"diagram", "one", "two"}, 1, "Error: expected at most 1 arguments for devices, got 2\n"},
			{"diagram-missing", []string{"diagram"}, 1, "Error: expected at least 1 arguments for devices, got 0\n"},
			{"uefi-extra", []string{"uefi", "one", "two", "three"}, 1, "Error: expected at most 2 arguments for operands, got 3\n"},
			{"uefi-missing", []string{"uefi"}, 1, "Error: expected at least 2 arguments for operands, got 0\n"},
			{"unknown-root-flag", []string{"--bogus"}, 1, "Error: flag provided but not defined: -bogus\n"},
			{"root-file", []string{"--file", "fstab"}, 1, "Error: flag provided but not defined: -file\n"},
			{"root-file-before-edit", []string{"--file", "fstab", "edit", "--backup-dir", "backup"}, 1, "Error: flag provided but not defined: -file\n"},
			{"root-snapshot-before-edit", []string{"--snapshot", "-", "edit", "--backup-dir", "backup"}, 1, "Error: flag provided but not defined: -snapshot\n"},
			{"root-verify-before-edit", []string{"--verify", "edit", "--backup-dir", "backup"}, 1, "Error: flag provided but not defined: -verify\n"},
			{"snapshot-with-reload", []string{"verify", "--snapshot", "-", "--systemd-reload", "auto"}, 1, "Error: flag provided but not defined: -systemd-reload\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var stderr bytes.Buffer
				got := generatedRun(tc.args, &stderr)
				if got != tc.wantStatus {
					t.Fatalf("status=%d want %d (stderr=%q)", got, tc.wantStatus, stderr.String())
				}
				if stderr.String() != tc.wantStderr {
					t.Fatalf("stderr=%q want %q", stderr.String(), tc.wantStderr)
				}
			})
		}
	})

	t.Run("short -file flag binds cleanly to verify", func(t *testing.T) {
		dir := t.TempDir()
		fstab := dir + "/fstab"
		// An invalid path still proves -file was parsed and bound without flag error.
		var stderr bytes.Buffer
		got := generatedRun([]string{"verify", "-file", fstab}, &stderr)
		if got != 1 || !strings.Contains(stderr.String(), fstab) {
			t.Fatalf("unexpected short -file routing: status=%d stderr=%q", got, stderr.String())
		}
	})
}
