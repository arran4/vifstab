package rcs

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	rcslib "github.com/arran4/golang-rcs"
)

// This regression deliberately uses the released library's checkout path, not
// the consumer's own interpretation of historical revision text.
func TestRCSHistoryIsIndependentlyRecoverable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("USER", "fixture")
	revisions := [][]byte{
		[]byte("first\n"),
		[]byte("second\n"),
		[]byte("third without final LF"),
		{},
		[]byte("literal @ and $Id$\r\n"),
	}
	for i, want := range revisions {
		if err := Update("/etc/fstab", want, Config{Dir: dir}); err != nil {
			t.Fatalf("revision %d: %v", i+1, err)
		}
		archive, err := os.ReadFile(filepath.Join(dir, "fstab,v"))
		if err != nil {
			t.Fatal(err)
		}
		f, err := rcslib.ParseFile(bytes.NewReader(archive))
		if err != nil {
			t.Fatal(err)
		}
		for j, original := range revisions[:i+1] {
			out, err := f.Checkout("", rcslib.WithRevision(fmt.Sprintf("1.%d", j+1)))
			if err != nil || !bytes.Equal([]byte(out.Content), original) {
				t.Fatalf("after checkin %d, revision %d is not independently recoverable: %v", i+1, j+1, err)
			}
		}
	}
}
