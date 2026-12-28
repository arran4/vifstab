package workflow

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func workflowRootSections(text string, indent int) map[string]string {
	pattern := regexp.MustCompile(fmtIndentSection(indent))
	locs := pattern.FindAllStringSubmatchIndex(text, -1)
	sections := map[string]string{}
	for i, loc := range locs {
		end := len(text)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		sections[text[loc[2]:loc[3]]] = text[loc[1]:end]
	}
	return sections
}

func fmtIndentSection(indent int) string {
	return `(?m)^` + strings.Repeat(" ", indent) + `([a-zA-Z][a-zA-Z0-9_-]*):[^\n]*(?:\n|$)`
}

func parsePermissions(t *testing.T, block string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, line := range strings.Split(block, "\n") {
		line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok || strings.Contains(v, ":") {
			t.Fatalf("unsupported permissions line %q", line)
		}
		out[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return out
}

func TestAllWorkflowsSecurityAndArtifactGates(t *testing.T) {
	wfDir := filepath.Join("..", "..", ".github", "workflows")
	entries, err := os.ReadDir(wfDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no workflow files found")
	}

	pinnedUses := regexp.MustCompile(`uses:\s*[A-Za-z0-9_./-]+@[0-9a-f]{40}(\s+#.*)?$`)
	for _, entry := range entries {
		if entry.IsDir() || (!strings.HasSuffix(entry.Name(), ".yml") && !strings.HasSuffix(entry.Name(), ".yaml")) {
			continue
		}
		t.Run(entry.Name(), func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(wfDir, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			text := string(data)
			if strings.Contains(text, "pull_request_target") {
				t.Fatal("pull_request_target is forbidden")
			}

			root := workflowRootSections(text, 0)
			defaults := parsePermissions(t, root["permissions"])
			if len(defaults) != 1 || defaults["contents"] != "read" {
				t.Fatalf("workflow default permissions must be contents: read, got %v", defaults)
			}

			jobs := workflowRootSections(root["jobs"], 2)
			if len(jobs) == 0 {
				t.Fatal("workflow has no jobs")
			}
			for jobName, job := range jobs {
				fields := workflowRootSections(job, 4)
				perms := defaults
				if block, ok := fields["permissions"]; ok {
					perms = parsePermissions(t, block)
				}
				for scope, val := range perms {
					if val != "write" {
						continue
					}
					allowed := (entry.Name() == "ci.yml" && jobName == "go-fmt-pr" && (scope == "contents" || scope == "pull-requests")) ||
						(entry.Name() == "ci.yml" && jobName == "goreleaser" && (scope == "contents" || scope == "packages")) ||
						(entry.Name() == "pages.yml" && jobName == "deploy" && (scope == "pages" || scope == "id-token"))
					if !allowed {
						t.Errorf("unexpected write permission %s=%s in %s/%s", scope, val, entry.Name(), jobName)
					}
				}

				lines := strings.Split(job, "\n")
				for i, line := range lines {
					trimmed := strings.TrimSpace(line)
					if strings.HasPrefix(trimmed, "uses:") || strings.HasPrefix(trimmed, "- uses:") {
						checkLine := strings.TrimPrefix(trimmed, "- ")
						if !pinnedUses.MatchString(checkLine) {
							t.Errorf("%s/%s uses unpinned action: %s", entry.Name(), jobName, trimmed)
						}
					}
					if strings.Contains(line, "uses: actions/checkout@") {
						persist := ""
						for j := i + 1; j < len(lines) && !strings.HasPrefix(lines[j], "      - "); j++ {
							if strings.Contains(lines[j], "persist-credentials:") {
								persist = strings.TrimSpace(strings.SplitN(lines[j], ":", 2)[1])
								break
							}
						}
						wantPersist := "false"
						if entry.Name() == "ci.yml" && jobName == "go-fmt-pr" {
							wantPersist = "true"
						}
						if persist != wantPersist {
							t.Errorf("%s/%s persist-credentials = %q, want %q", entry.Name(), jobName, persist, wantPersist)
						}
					}
					if strings.HasPrefix(line, "        run:") {
						if strings.Contains(line, "${{") {
							t.Errorf("%s/%s interpolates expression in shell: %s", entry.Name(), jobName, line)
						}
						for j := i + 1; j < len(lines) && (strings.TrimSpace(lines[j]) == "" || strings.HasPrefix(lines[j], "          ")); j++ {
							if strings.Contains(lines[j], "${{") {
								t.Errorf("%s/%s interpolates expression in shell: %s", entry.Name(), jobName, lines[j])
							}
						}
					}
					if strings.Contains(line, "upload-artifact") || strings.Contains(line, "upload-pages-artifact") {
						retention := ""
						for j := i + 1; j < len(lines) && !strings.HasPrefix(lines[j], "      - "); j++ {
							if strings.Contains(lines[j], "retention-days:") {
								retention = strings.TrimSpace(strings.SplitN(lines[j], ":", 2)[1])
								break
							}
						}
						if retention != "1" {
							t.Errorf("%s/%s artifact upload retention-days = %q, want \"1\"", entry.Name(), jobName, retention)
						}
					}
				}
			}
		})
	}
}

func TestReleaseAndSnapshotSafetyGates(t *testing.T) {
	root := filepath.Join("..", "..")
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	goreleaser := read(".goreleaser.yaml")
	for _, req := range []string{"ghcr.io/arran4/vifstab", "amd64", "arm64", "THIRD_PARTY_NOTICES.txt", "org.opencontainers.image.source", "checksums.txt", "sha256"} {
		if !strings.Contains(goreleaser, req) {
			t.Errorf(".goreleaser.yaml missing %q", req)
		}
	}

	ci := read(".github/workflows/ci.yml")
	jobs := workflowRootSections(workflowRootSections(ci, 0)["jobs"], 2)

	if !strings.Contains(jobs["go-test"], "govulncheck") {
		t.Fatal("go-test must run govulncheck")
	}

	snapshot := jobs["goreleaser-snapshot"]
	if snapshot == "" {
		t.Fatal("missing goreleaser-snapshot job")
	}
	if strings.Contains(snapshot, "packages: write") || strings.Contains(snapshot, "docker/login-action") || strings.Contains(snapshot, "secrets.") {
		t.Fatal("goreleaser-snapshot must not hold publication credentials")
	}
	for _, req := range []string{"release --snapshot --clean", "scripts/test-container-images.sh", "1.26.11"} {
		if !strings.Contains(snapshot, req) {
			t.Fatalf("goreleaser-snapshot missing %q", req)
		}
	}
	if !strings.Contains(snapshot, "docker/setup-qemu-action") {
		t.Fatal("goreleaser-snapshot must install QEMU before multi-arch container builds")
	}

	release := jobs["goreleaser"]
	if release == "" {
		t.Fatal("missing goreleaser job")
	}
	for _, req := range []string{"packages: write", "registry: ghcr.io", "needs: [route, golangci, go-test, go-vet, prepare-release-tag]", "1.26.11", "docker/setup-qemu-action"} {
		if !strings.Contains(release, req) {
			t.Errorf("goreleaser job missing %q", req)
		}
	}
	if !strings.Contains(jobs["go-fmt-pr"], "github.event_name == 'workflow_dispatch'") {
		t.Fatal("go-fmt-pr must require manual workflow_dispatch")
	}
}
