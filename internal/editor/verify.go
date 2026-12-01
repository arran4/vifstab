package editor

import (
	"context"
	"fmt"
	"io"

	"github.com/arran4/vifstab/internal/textinput"

	"github.com/arran4/vifstab/internal/config"
	"github.com/arran4/vifstab/internal/rules"
	_ "github.com/arran4/vifstab/internal/rules/builtin" // Register rules
	"github.com/arran4/vifstab/internal/rules/core"
	"sync"
)

type memoizedAPI struct {
	rules.API
	once      sync.Once
	inv       rules.BlockDeviceInventory
	err       error
	mountOnce sync.Once
	mountInfo []rules.MountInfoEntry
	mountErr  error
}

func (m *memoizedAPI) GetBlockDevices() (rules.BlockDeviceInventory, error) {
	m.once.Do(func() {
		m.inv, m.err = m.API.GetBlockDevices()
	})
	return m.inv, m.err
}

func (m *memoizedAPI) GetFileInfo(path string) (rules.FileInfoResult, error) {
	return rules.GetFileInfo(m.API, path)
}

func (m *memoizedAPI) GetSupportedFilesystems() (map[string]bool, error) {
	return rules.SupportedFilesystems(m.API)
}

func (m *memoizedAPI) GetMountInfo() ([]rules.MountInfoEntry, error) {
	m.mountOnce.Do(func() {
		m.mountInfo, m.mountErr = rules.GetMountInfo(m.API)
	})
	return m.mountInfo, m.mountErr
}

// VerifyAndLint scans/parses and lints a named fstab target using cfg.
func VerifyAndLint(cfg config.Config, api rules.API) ([]rules.ValidationIssue, error) {
	f, err := textinput.Open(cfg.FilePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read file for verification: %w", err)
	}
	defer func() {
		_ = f.Close()
	}()
	return VerifyAndLintReaderContext(f, api, rules.WithTargetFstab(context.Background(), cfg.FilePath))
}

// VerifyAndLintReader lints fstab entries directly from an io.Reader.
// The caller supplied data does not imply a host fstab path.
func VerifyAndLintReader(r io.Reader, api rules.API) ([]rules.ValidationIssue, error) {
	return VerifyAndLintReaderTarget(r, api, "")
}

// VerifyAndLintReaderTarget verifies an already opened named input, or an
// anonymous stream when path is empty. It does not reopen the source.
func VerifyAndLintReaderTarget(r io.Reader, api rules.API, path string) ([]rules.ValidationIssue, error) {
	return VerifyAndLintReaderContext(r, api, rules.WithTargetFstab(context.Background(), path))
}

// VerifyAndLintReaderContext verifies an already opened input using ctx to
// convey target identity and optional live-check settings.
func VerifyAndLintReaderContext(r io.Reader, api rules.API, ctx context.Context) ([]rules.ValidationIssue, error) {
	entries, err := core.ParseFstab(r)
	if err != nil {
		return nil, fmt.Errorf("failed to parse: %w", err)
	}
	return lintEntriesWithContext(ctx, entries, api)
}

// lintEntries validates a list of fstab entries against all registered rules.
func lintEntries(entries []*rules.FstabEntry, api rules.API) ([]rules.ValidationIssue, error) {
	return lintEntriesWithContext(context.Background(), entries, api)
}

func lintEntriesWithContext(ctx context.Context, entries []*rules.FstabEntry, api rules.API) ([]rules.ValidationIssue, error) {
	allRules := rules.GetAllRules()

	if rules.CacheFromContext(ctx) == nil {
		cache := rules.NewCache()
		if provider, ok := api.(interface{ ValidationCache() *rules.Cache }); ok {
			if captured := provider.ValidationCache(); captured != nil {
				cache = captured
			}
		}
		ctx = rules.WithCache(ctx, cache)
	}

	memoized := &memoizedAPI{API: api}

	var allIssues []rules.ValidationIssue
	for _, rule := range allRules {
		if fileRule, ok := rule.(rules.FileRule); ok {
			issues, err := fileRule.ValidateFile(ctx, memoized)
			if err != nil {
				return nil, fmt.Errorf("rule %s failed: %w", rule.Name(), err)
			}
			allIssues = append(allIssues, issues...)
		}
	}
	for _, entry := range entries {
		for _, r := range allRules {
			if _, ok := r.(rules.FileRule); ok {
				continue
			}
			issues, err := r.Validate(ctx, memoized, entry)
			if err != nil {
				return nil, fmt.Errorf("rule %s failed: %w", r.Name(), err)
			}
			if len(issues) > 0 && allIssues == nil {
				allIssues = make([]rules.ValidationIssue, 0, len(entries))
			}
			allIssues = append(allIssues, issues...)
		}
	}

	return allIssues, nil
}
