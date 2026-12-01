package editor

import (
	"strings"
	"testing"

	"github.com/arran4/vifstab/internal/rules"
)

type targetObservationAPI struct {
	rules.StaticAPI
	paths []string
}

func (a *targetObservationAPI) GetFileInfo(path string) (rules.FileInfoResult, error) {
	a.paths = append(a.paths, path)
	return rules.FileInfoResult{State: rules.Exists, Mode: 0666}, nil
}

func TestReaderTargetObservation(t *testing.T) {
	for _, path := range []string{"/etc/fstab", "/fixture/alternate", ""} {
		t.Run(path, func(t *testing.T) {
			api := &targetObservationAPI{}
			issues, err := VerifyAndLintReaderTarget(strings.NewReader("# empty\n"), api, path)
			if err != nil {
				t.Fatal(err)
			}
			if path == "" {
				if len(api.paths) != 0 || len(issues) != 0 {
					t.Fatalf("anonymous reader inspected a file: %v, %v", api.paths, issues)
				}
				return
			}
			if len(api.paths) != 1 || api.paths[0] != path {
				t.Fatalf("target observations = %v, want %q", api.paths, path)
			}
			if len(issues) != 1 || issues[0].Level != rules.IssueLevelWarning || !strings.Contains(issues[0].Message, path) {
				t.Fatalf("target warning missing: %v", issues)
			}
		})
	}
}

type namedReader struct {
	*strings.Reader
	name string
}

func (n namedReader) Name() string { return n.name }

func TestVerifyAndLintReaderIgnoresNamedReaderWithoutExplicitTarget(t *testing.T) {
	api := &targetObservationAPI{}
	issues, err := VerifyAndLintReader(namedReader{Reader: strings.NewReader("# empty\n"), name: "/etc/fstab"}, api)
	if err != nil {
		t.Fatal(err)
	}
	if len(api.paths) != 0 || len(issues) != 0 {
		t.Fatalf("anonymous VerifyAndLintReader inferred host target from Name(): paths=%v issues=%v", api.paths, issues)
	}
}
