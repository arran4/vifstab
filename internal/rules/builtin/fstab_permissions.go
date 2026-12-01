package builtin

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/arran4/vifstab/internal/rules"
)

type FstabPermissionsRule struct{}

func init() {
	rules.Register(&FstabPermissionsRule{})
}

func (r *FstabPermissionsRule) Name() string {
	return "fstab_permissions"
}

func (r *FstabPermissionsRule) Dependencies() []string {
	return nil
}

func (r *FstabPermissionsRule) Validate(ctx context.Context, api rules.API, entry *rules.FstabEntry) ([]rules.ValidationIssue, error) {
	cache := rules.CacheFromContext(ctx)
	if cache != nil {
		if _, ok := cache.Get("fstab_permissions_checked"); ok {
			return nil, nil
		}
		cache.Set("fstab_permissions_checked", true)
	} else if entry.LineNum > 1 {
		return nil, nil
	}
	return r.validateTarget(ctx, api, entry.RawLine)
}

func (r *FstabPermissionsRule) ValidateFile(ctx context.Context, api rules.API) ([]rules.ValidationIssue, error) {
	cache := rules.CacheFromContext(ctx)
	if cache != nil {
		if _, ok := cache.Get("fstab_permissions_checked"); ok {
			return nil, nil
		}
		cache.Set("fstab_permissions_checked", true)
	}
	return r.validateTarget(ctx, api, "")
}

func (r *FstabPermissionsRule) validateTarget(ctx context.Context, api rules.API, rawLine string) ([]rules.ValidationIssue, error) {
	targetPath := rules.TargetFstabFromContext(ctx)
	if targetPath == "" {
		if rules.TargetFstabSpecified(ctx) {
			return nil, nil
		}
		targetPath = "/etc/fstab"
	}

	info, err := rules.GetFileInfo(api, targetPath)
	if err != nil {
		return nil, nil
	}

	isConfiguredSystem := isSystemFstab(targetPath)
	isSystemTarget := isConfiguredSystem || info.SystemFstabAlias
	resolvedDisplay := targetPath
	if info.ResolvedPath != "" {
		resolvedDisplay = info.ResolvedPath
	}

	var issues []rules.ValidationIssue

	if isConfiguredSystem && (info.IsSymlink || info.ParentSymlink) {
		if info.State == rules.Exists {
			issues = append(issues, rules.ValidationIssue{
				Message: fmt.Sprintf("system fstab path '%s' resolves via symlink to '%s'; symlinks are preserved, review resolved target permissions", targetPath, resolvedDisplay),
				Line:    rawLine,
				Level:   rules.IssueLevelWarning,
			})
		} else {
			issues = append(issues, rules.ValidationIssue{
				Message: fmt.Sprintf("system fstab path '%s' resolves via symlink (target '%s' metadata unavailable)", targetPath, resolvedDisplay),
				Line:    rawLine,
				Level:   rules.IssueLevelWarning,
			})
		}
	} else if !isConfiguredSystem && info.SystemFstabAlias {
		if info.SystemFstabResolved != "" && resolvedDisplay == info.SystemFstabResolved && targetPath == resolvedDisplay {
			issues = append(issues, rules.ValidationIssue{
				Message: fmt.Sprintf("target '%s' is the resolved target of system fstab '/etc/fstab'; applying system fstab security checks", targetPath),
				Line:    rawLine,
				Level:   rules.IssueLevelWarning,
			})
		} else {
			issues = append(issues, rules.ValidationIssue{
				Message: fmt.Sprintf("fstab path '%s' resolves to system fstab target '%s'; applying system fstab security checks", targetPath, resolvedDisplay),
				Line:    rawLine,
				Level:   rules.IssueLevelWarning,
			})
		}
	}

	if info.State != rules.Exists {
		// Unknown or unavailable target metadata means unknown, not insecure or safe.
		return issues, nil
	}

	targetDesc := fmt.Sprintf("'%s'", targetPath)
	if info.ResolvedPath != "" && info.ResolvedPath != targetPath {
		targetDesc = fmt.Sprintf("'%s' (resolved to '%s')", targetPath, info.ResolvedPath)
	}

	// Check unexpected owner for system target
	if isSystemTarget && info.UID != nil && *info.UID != 0 {
		issues = append(issues, rules.ValidationIssue{
			Message: fmt.Sprintf("fstab target %s is owned by uid %d, expected root (0); recommended root:root ownership", targetDesc, *info.UID),
			Line:    rawLine,
			Level:   rules.IssueLevelWarning,
		})
	}

	// Check world-writable permissions
	perm := info.Mode.Perm()
	if perm&0002 != 0 {
		issues = append(issues, rules.ValidationIssue{
			Message: fmt.Sprintf("fstab target %s is world-writable (mode %04o); recommended 0644 or 0600", targetDesc, perm),
			Line:    rawLine,
			Level:   rules.IssueLevelWarning,
		})
	}

	// Check group-writable by non-root group on system target
	if isSystemTarget && (perm&0020 != 0) && info.GID != nil && *info.GID != 0 {
		issues = append(issues, rules.ValidationIssue{
			Message: fmt.Sprintf("fstab target %s is group-writable by non-root gid %d (mode %04o); recommended removing group write permission", targetDesc, *info.GID, perm),
			Line:    rawLine,
			Level:   rules.IssueLevelWarning,
		})
	}

	// Check ACL write exposure
	if info.HasWriteACL != nil && *info.HasWriteACL {
		msg := fmt.Sprintf("fstab target %s has ACL granting write access to non-root users; recommended removing write ACL", targetDesc)
		if !isSystemTarget {
			msg = fmt.Sprintf("fstab target %s has ACL granting write access to non-owner users; recommended removing write ACL", targetDesc)
		}
		issues = append(issues, rules.ValidationIssue{
			Message: msg,
			Line:    rawLine,
			Level:   rules.IssueLevelWarning,
		})
	}

	return issues, nil
}

func isSystemFstab(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	return filepath.Clean(path) == "/etc/fstab"
}
