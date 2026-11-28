package rcs

import (
	"os"
	"path/filepath"
	"testing"
)

type archiveOSLookup struct{}
func (archiveOSLookup) Stat(path string) (os.FileInfo, error) { return os.Stat(path) }
func (archiveOSLookup) Lstat(path string) (os.FileInfo, error) { return os.Lstat(path) }

func TestConventionalArchiveDiscovery(t *testing.T) {
	for _, tc := range []struct {
		name string
		adjacent, rcsDir, rcsArchive, systemArchive, systemFile, explicit bool
		want string
		fail bool
	}{
		{name:"adjacent default", want:"sample,v"},
		{name:"existing RCS directory", rcsDir:true, want:"RCS/sample,v"},
		{name:"existing adjacent beats empty RCS directory", adjacent:true, rcsDir:true, want:"sample,v"},
		{name:"existing conventional archive", rcsDir:true, rcsArchive:true, want:"RCS/sample,v"},
		{name:"both histories", adjacent:true, rcsDir:true, rcsArchive:true, fail:true},
		{name:"system default", systemFile:true, want:"state/sample,v"},
		{name:"system RCS directory override", systemFile:true, rcsDir:true, want:"RCS/sample,v"},
		{name:"system existing adjacent override", systemFile:true, adjacent:true, want:"sample,v"},
		{name:"competing system history", systemFile:true, systemArchive:true, rcsDir:true, fail:true},
		{name:"explicit override", explicit:true, adjacent:true, rcsDir:true, rcsArchive:true, want:"explicit/sample,v"},
	}{
		t.Run(tc.name, func(t *testing.T){
			root:=t.TempDir()
			source:=filepath.Join(root,"sample")
			mkdir:=func(name string){t.Helper(); if err:=os.Mkdir(filepath.Join(root,name),0700);err!=nil{t.Fatal(err)}}
			write:=func(name string){t.Helper(); if err:=os.WriteFile(filepath.Join(root,name),[]byte("fixture"),0600);err!=nil{t.Fatal(err)}}
			if tc.rcsDir {mkdir("RCS")}
			if tc.adjacent {write("sample,v")}
			if tc.rcsArchive {write("RCS/sample,v")}
			if tc.systemArchive {mkdir("state");write("state/sample,v")}
			explicit:=""
			if tc.explicit {explicit=filepath.Join(root,"explicit")}
			got,err:=SelectArchive(archiveOSLookup{},source,explicit,filepath.Join(root,"state"),tc.systemFile)
			if tc.fail {
				if err==nil {t.Fatal("ambiguous history accepted")}
				return
			}
			if err!=nil||got.Path!=filepath.Join(root,tc.want){t.Fatalf("got %+v %v want %s",got,err,tc.want)}
			if _,err:=os.Stat(filepath.Join(root,"explicit"));!os.IsNotExist(err){t.Fatal("selection created explicit directory")}
			if !tc.systemArchive {if _,err:=os.Stat(filepath.Join(root,"state"));!os.IsNotExist(err){t.Fatal("selection created state directory")}}
		})
	}
}

func TestArchiveSelectionRefusesNonregularAndUnresolvedPaths(t *testing.T) {
	root:=t.TempDir()
	source:=filepath.Join(root,"sample")
	if err:=os.Symlink("missing",source+",v");err!=nil{t.Fatal(err)}
	if _,err:=SelectArchive(archiveOSLookup{},source,"","",false);err==nil{t.Fatal("archive symlink accepted")}
	if _,err:=SelectArchive(archiveOSLookup{},"relative/path","","",false);err==nil{t.Fatal("relative unresolved source accepted")}
	if _,err:=SelectArchive(archiveOSLookup{},filepath.Join(root,"other"),"","",true);err==nil{t.Fatal("invented system default")}
}
