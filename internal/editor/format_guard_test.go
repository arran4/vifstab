package editor

import (
	"errors"
	"io"
	"testing"
	"testing/fstest"

	"github.com/arran4/vifstab/internal/config"
)

func TestFormatInPlaceDetectsDriftWithoutHistory(t *testing.T) {
	f := &mockFS{mfs: fstest.MapFS{"fstab": {Data: []byte("# original\n"), Mode: 0644}}}
	cfg := config.Config{FilePath: "fstab", MetadataPolicy: config.MetadataPolicyBestEffort}
	err := FormatInPlace(cfg, Dependencies{FS: f}, func(input io.Reader, output io.Writer) error {
		got, err := io.ReadAll(input)
		if err != nil || string(got) != "# original\n" {
			t.Fatalf("original input = %q, err = %v", got, err)
		}
		f.mfs["fstab"].Data = []byte("# changed externally\n")
		_, err = io.WriteString(output, "# formatted\n")
		return err
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected drift error, got %v", err)
	}
	if got := string(f.mfs["fstab"].Data); got != "# changed externally\n" {
		t.Fatalf("source overwritten: %q", got)
	}
}

type shortWriteFS struct{ *mockFS }
type shortWriteTemp struct{ TempFile }

func (t shortWriteTemp) Write(data []byte) (int, error) {
	if len(data) == 0 {
		return 0, nil
	}
	return t.TempFile.Write(data[:len(data)-1])
}

func (f shortWriteFS) CreateTemp(dir, pattern string) (TempFile, error) {
	file, err := f.mockFS.CreateTemp(dir, pattern)
	if err != nil {
		return nil, err
	}
	return shortWriteTemp{file}, nil
}

func TestSaveRefusesShortWrite(t *testing.T) {
	f := shortWriteFS{&mockFS{mfs: fstest.MapFS{"fstab": {Data: []byte("original"), Mode: 0644}}}}
	res := SaveAndVersion(config.Config{FilePath: "fstab"}, []byte("replacement"), f)
	if res.Saved || !errors.Is(res.Err, io.ErrShortWrite) {
		t.Fatalf("unexpected result: %+v", res)
	}
	if got := string(f.mfs["fstab"].Data); got != "original" {
		t.Fatalf("source overwritten: %q", got)
	}
}
