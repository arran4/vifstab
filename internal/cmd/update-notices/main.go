// Command update-notices generates license notices for release artifacts.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type module struct {
	Path string
	Dir  string
	Main bool
}

type source struct {
	name, dir string
	recursive bool
}

func goOutput(args ...string) ([]byte, error) {
	cmd := exec.Command("go", args...)
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w", strings.Join(args, " "), err)
	}
	return data, nil
}

func moduleSources(data []byte) ([]source, error) {
	var out []source
	decoder := json.NewDecoder(bytes.NewReader(data))
	for {
		var mod module
		if err := decoder.Decode(&mod); errors.Is(err, io.EOF) {
			return out, nil
		} else if err != nil {
			return nil, err
		}
		if mod.Main {
			continue
		}
		if mod.Path == "" || mod.Dir == "" {
			return nil, fmt.Errorf("missing module path or directory: %q", mod.Path)
		}
		out = append(out, source{mod.Path, mod.Dir, true})
	}
}

func noticeName(name string) bool {
	for _, prefix := range []string{"LICENSE", "LICENCE", "COPYING", "NOTICE", "COPYRIGHT"} {
		if strings.HasPrefix(strings.ToUpper(name), prefix) {
			return true
		}
	}
	return false
}

func render(sources []source) ([]byte, error) {
	var out bytes.Buffer
	out.WriteString("Third-party notices\n\nLicense texts from the Go module graph (including build/test modules), the pinned CLI generator templates and the Go standard library. Some listed modules are not linked into the binary. Module versions and integrity are recorded by go.mod/go.sum and the pinned generation directive. Regenerate with go run ./internal/cmd/update-notices after updates.\n\n")
	for _, src := range sources {
		var names []string
		if src.recursive {
			err := filepath.WalkDir(src.dir, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if entry.Type().IsRegular() && noticeName(entry.Name()) {
					names = append(names, path)
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
		} else {
			names = append(names, filepath.Join(src.dir, "LICENSE"))
		}
		if len(names) == 0 {
			return nil, fmt.Errorf("no license/notice files found for %s; manual provenance review required", src.name)
		}
		sort.Strings(names)
		fmt.Fprintf(&out, "%s\n\n", src.name)
		for _, name := range names {
			data, err := os.ReadFile(name)
			if err != nil {
				return nil, err
			}
			rel, err := filepath.Rel(src.dir, name)
			if err != nil {
				return nil, err
			}
			fmt.Fprintf(&out, "%s\n\n%s\n\n", filepath.ToSlash(rel), strings.TrimRightFunc(string(data), func(r rune) bool {
				return r == ' ' || r == '\t' || r == '\n' || r == '\r'
			}))
		}
	}
	return out.Bytes(), nil
}

func generate() ([]byte, error) {
	if _, err := goOutput("mod", "download", "all"); err != nil {
		return nil, err
	}
	data, err := goOutput("list", "-m", "-json", "all")
	if err != nil {
		return nil, err
	}
	sources, err := moduleSources(data)
	if err != nil {
		return nil, err
	}
	// The generated CLI incorporates template source independently of runtime imports.
	// Keep this version in sync with the pinned generation directive.
	generator, err := goOutput("mod", "download", "-json", "github.com/arran4/go-subcommand@v0.0.32")
	if err != nil {
		return nil, err
	}
	extra, err := moduleSources(generator)
	if err != nil {
		return nil, err
	}
	sources = append(sources, extra...)
	sort.Slice(sources, func(i, j int) bool {
		return sources[i].name < sources[j].name
	})
	root, err := goOutput("env", "GOROOT")
	if err != nil {
		return nil, err
	}
	return render(append([]source{{"Go standard library", strings.TrimSpace(string(root)), false}}, sources...))
}

func run(check bool) error {
	data, err := generate()
	if err != nil {
		return err
	}
	const target = "THIRD_PARTY_NOTICES.txt"
	if check {
		current, err := os.ReadFile(target)
		if err != nil {
			return err
		}
		if !bytes.Equal(current, data) {
			return fmt.Errorf("%s needs regeneration and review", target)
		}
		return nil
	}
	return os.WriteFile(target, data, 0644)
}

func main() {
	check := flag.Bool("check", false, "verify existing notices match generated content")
	flag.Parse()
	if err := run(*check); err != nil {
		log.Fatal(err)
	}
}
