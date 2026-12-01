package options

import (
	"context"
	"fmt"
	"strconv"

	"github.com/arran4/vifstab/internal/rules"
)

func validateOctalPermission(ctx context.Context, api rules.API, entry *rules.FstabEntry, fsName, key, val string, hasVal bool, allOpts map[string]OptionState, customErrFormat string, maxVal uint64) []rules.ValidationIssue {
	if issues := (OctalOption{CustomErrFormat: customErrFormat}).ValidateOption(ctx, api, entry, fsName, key, val, hasVal, allOpts); len(issues) > 0 {
		return issues
	}
	parsed, err := strconv.ParseUint(val, 8, 32)
	if err != nil || parsed > maxVal {
		return []rules.ValidationIssue{{
			Message: fmt.Sprintf("Invalid value '%s' for %s mount option '%s' on line %d, must be an octal permission between 0 and %04o", val, fsName, key, entry.LineNum, maxVal),
			Line:    entry.RawLine,
			Level:   rules.IssueLevelError,
		}}
	}
	return nil
}

// UmaskOption validates octal umask permissions (0..0777, e.g. 022, 077, 0022).
type UmaskOption struct {
	CustomErrFormat string
}

func (u UmaskOption) ValidateOption(ctx context.Context, api rules.API, entry *rules.FstabEntry, fsName string, key string, val string, hasVal bool, allOpts map[string]OptionState) []rules.ValidationIssue {
	return validateOctalPermission(ctx, api, entry, fsName, key, val, hasVal, allOpts, u.CustomErrFormat, 0777)
}

// ModeOption validates octal mode permissions (0..07777, e.g. 0755, 0644, 1777).
type ModeOption struct {
	CustomErrFormat string
}

func (m ModeOption) ValidateOption(ctx context.Context, api rules.API, entry *rules.FstabEntry, fsName string, key string, val string, hasVal bool, allOpts map[string]OptionState) []rules.ValidationIssue {
	return validateOctalPermission(ctx, api, entry, fsName, key, val, hasVal, allOpts, m.CustomErrFormat, 07777)
}

// FileModeOption validates file octal mode permissions (0..07777).
type FileModeOption struct {
	CustomErrFormat string
}

func (f FileModeOption) ValidateOption(ctx context.Context, api rules.API, entry *rules.FstabEntry, fsName string, key string, val string, hasVal bool, allOpts map[string]OptionState) []rules.ValidationIssue {
	return validateOctalPermission(ctx, api, entry, fsName, key, val, hasVal, allOpts, f.CustomErrFormat, 07777)
}

// DirModeOption validates directory octal mode permissions (0..07777).
type DirModeOption struct {
	CustomErrFormat string
}

func (d DirModeOption) ValidateOption(ctx context.Context, api rules.API, entry *rules.FstabEntry, fsName string, key string, val string, hasVal bool, allOpts map[string]OptionState) []rules.ValidationIssue {
	return validateOctalPermission(ctx, api, entry, fsName, key, val, hasVal, allOpts, d.CustomErrFormat, 07777)
}
