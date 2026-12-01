package cli

import (
	"strings"
	"testing"
)

func TestVerifyCheckLiveMountsIncompatibleFlags(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "with static",
			err:  Verify("", "", "", true, false, true, map[string]bool{"static": true, "check-live-mounts": true}),
			want: "--check-live-mounts cannot be combined with --static",
		},
		{
			name: "with snapshot",
			err:  Verify("", "case.txtar", "", false, false, true, map[string]bool{"snapshot": true, "check-live-mounts": true}),
			want: "--check-live-mounts cannot be combined with --snapshot",
		},
		{
			name: "with capture",
			err:  Verify("", "", "out.txtar", false, false, true, map[string]bool{"capture": true, "check-live-mounts": true}),
			want: "--check-live-mounts cannot be combined with --capture",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err == nil || !strings.Contains(tc.err.Error(), tc.want) {
				t.Fatalf("got err=%v, want substring %q", tc.err, tc.want)
			}
		})
	}
}
