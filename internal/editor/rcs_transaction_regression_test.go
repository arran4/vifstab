package editor

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	rcslib "github.com/arran4/golang-rcs"
	"github.com/arran4/vifstab/internal/config"
)

type preimageCheckingFS struct {
	FS
	live, archive string
	want []byte
	checked bool
	t *testing.T
}

func (f *preimageCheckingFS) Rename(oldpath, newpath string) error {
	if newpath == f.live {
		f.t.Helper()
		data, err := os.ReadFile(f.archive)
		if err != nil {
			f.t.Fatalf("live replacement before readable pre-image: %v", err)
		}
		history, err := rcslib.ParseFile(bytes.NewReader(data))
		if err != nil {
			f.t.Fatalf("live replacement before parseable pre-image: %v", err)
		}
		out, err := history.Checkout("")
		if err != nil || !bytes.Equal([]byte(out.Content), f.want) {
			f.t.Fatalf("live replacement before verified pre-image: %v", err)
		}
		f.checked = true
	}
	return f.FS.Rename(oldpath, newpath)
}

func TestVersionedSaveSecuresOriginalBeforeLiveRename(t *testing.T) {
	for _, old := range []string{"original\n", ""} {
		t.Run("original="+old, func(t *testing.T) {
			root := t.TempDir()
			live := filepath.Join(root, "fstab")
			dir := filepath.Join(root, "backup")
			if err := os.WriteFile(live, []byte(old), 0600); err != nil {
				t.Fatal(err)
			}
			fs := &preimageCheckingFS{FS: DefaultFS, live: live, archive: filepath.Join(dir,"fstab,v"), want: []byte(old), t: t}
			result := SaveAndVersion(config.Config{FilePath: live, BackupDir: dir}, []byte("installed\n"), fs)
			if result.Err != nil || !result.Saved || !result.Versioned || !fs.checked {
				t.Fatalf("incomplete transaction: %+v", result)
			}
		})
	}
}

func TestVersionedSaveRefusesCorruptHistoryBeforeLiveRename(t *testing.T) {
	root := t.TempDir()
	live := filepath.Join(root, "fstab")
	dir := filepath.Join(root,"backup")
	if err := os.Mkdir(dir,0700); err != nil {t.Fatal(err)}
	old := []byte("original\n")
	if err := os.WriteFile(live,old,0600); err != nil {t.Fatal(err)}
	archive := filepath.Join(dir,"fstab,v")
	corrupt := []byte("not an RCS archive")
	if err := os.WriteFile(archive,corrupt,0600); err != nil {t.Fatal(err)}
	result := SaveAndVersion(config.Config{FilePath:live,BackupDir:dir},[]byte("must not install\n"),DefaultFS)
	if result.Err == nil || result.Saved {t.Fatalf("corruption did not block replacement: %+v",result)}
	got,err:=os.ReadFile(live)
	if err!=nil||!bytes.Equal(got,old){t.Fatalf("live file changed: %q %v",got,err)}
	got,err=os.ReadFile(archive)
	if err!=nil||!bytes.Equal(got,corrupt){t.Fatalf("archive changed: %q %v",got,err)}
}
