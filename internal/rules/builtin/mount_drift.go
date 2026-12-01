package builtin

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/arran4/vifstab/internal/rules"
)

// MountDriftRule compares configured fstab mount options against active
// mountinfo observations when live mount checking is explicitly enabled.
type MountDriftRule struct{}

func init() {
	rules.Register(&MountDriftRule{})
}

func (r *MountDriftRule) Name() string {
	return "MountDrift"
}

func (r *MountDriftRule) Dependencies() []string {
	return nil
}

func (r *MountDriftRule) Validate(ctx context.Context, api rules.API, entry *rules.FstabEntry) ([]rules.ValidationIssue, error) {
	if !rules.LiveMountChecksEnabled(ctx) {
		return nil, nil
	}
	if len(entry.Fields) < 4 {
		return nil, nil
	}

	dev := entry.Fields[0]
	mountpoint := entry.Fields[1]
	fstype := entry.Fields[2]
	cfgOpts := rules.SplitOptions(entry.Fields[3])

	if shouldSkipMountDriftEntry(mountpoint, fstype, cfgOpts) {
		return nil, nil
	}

	mounts, err := rules.CachedMountInfo(ctx, api)
	if err != nil {
		if errors.Is(err, rules.ErrStaticObservation) {
			return nil, nil
		}
		if reportMountInfoUnavailableOnce(ctx) {
			return []rules.ValidationIssue{{
				Message: fmt.Sprintf("Live mount drift check unavailable: %v", err),
				Line:    entry.RawLine,
				Level:   rules.IssueLevelInfo,
			}}, nil
		}
		return nil, nil
	}

	live, ok := correlateLiveMount(api, mounts, dev, mountpoint, fstype, cfgOpts)
	if !ok {
		return nil, nil
	}

	return buildMountDriftIssues(entry.RawLine, mountpoint, fstype, cfgOpts, live), nil
}

func shouldSkipMountDriftEntry(mountpoint, fstype string, cfgOpts []string) bool {
	if !strings.HasPrefix(mountpoint, "/") {
		return true
	}
	switch fstype {
	case "swap", "none", "ignore", "bind":
		return true
	}
	return hasExactOption(cfgOpts, "bind") || hasExactOption(cfgOpts, "rbind")
}

func reportMountInfoUnavailableOnce(ctx context.Context) bool {
	c := rules.CacheFromContext(ctx)
	if c == nil {
		return true
	}
	const key rules.CacheKey = "mount_drift_unavailable_reported"
	if _, seen := c.Get(key); seen {
		return false
	}
	c.Set(key, true)
	return true
}

func correlateLiveMount(api rules.API, mounts []rules.MountInfoEntry, dev, mountpoint, fstype string, cfgOpts []string) (rules.MountInfoEntry, bool) {
	targetMP := path.Clean(mountpoint)
	var matches []rules.MountInfoEntry
	for _, m := range mounts {
		if path.Clean(m.MountPoint) == targetMP {
			matches = append(matches, m)
		}
	}
	if len(matches) == 0 {
		return rules.MountInfoEntry{}, false
	}

	// Evaluate the top-most mount at this mountpoint; obscured lower mounts do
	// not reflect the active VFS view.
	top := matches[len(matches)-1]
	if top.Root != "" && top.Root != "/" {
		if !btrfsSubvolMatches(fstype, cfgOpts, top) {
			return rules.MountInfoEntry{}, false
		}
	}
	if !liveMountSourceMatches(api, dev, fstype, top) {
		return rules.MountInfoEntry{}, false
	}
	return top, true
}

func btrfsSubvolMatches(fstype string, cfgOpts []string, top rules.MountInfoEntry) bool {
	if !strings.EqualFold(fstype, "btrfs") || !strings.EqualFold(top.FSType, "btrfs") {
		return false
	}
	cfgSubvol, hasCfg := optionValue(cfgOpts, "subvol")
	liveSubvol, hasLive := optionValue(top.SuperOptions, "subvol")
	if !hasCfg || !hasLive {
		return false
	}
	return strings.TrimPrefix(cfgSubvol, "/") == strings.TrimPrefix(liveSubvol, "/")
}

func liveMountSourceMatches(api rules.API, dev, fstype string, m rules.MountInfoEntry) bool {
	if isPseudoOrVirtualFSType(fstype) {
		return strings.EqualFold(m.FSType, fstype)
	}
	resolved := api.ResolveDevicePath(dev)
	if m.MountSource == dev || m.MountSource == resolved || path.Clean(m.MountSource) == path.Clean(dev) {
		return true
	}
	inv, err := api.GetBlockDevices()
	if err != nil || !inv.Available {
		return false
	}
	cfgDev := inv.Resolve(dev)
	if cfgDev == nil {
		return false
	}
	liveDev := inv.Resolve(m.MountSource)
	if liveDev != nil {
		if cfgDev.Path != "" && liveDev.Path != "" {
			return cfgDev.Path == liveDev.Path
		}
		if cfgDev.DeviceID != "" && liveDev.DeviceID != "" {
			return cfgDev.DeviceID == liveDev.DeviceID
		}
	}
	if cfgDev.Path != "" && m.MountSource == cfgDev.Path {
		return true
	}
	return slices.Contains(cfgDev.Aliases, m.MountSource)
}

func isPseudoOrVirtualFSType(fstype string) bool {
	switch strings.ToLower(fstype) {
	case "tmpfs", "proc", "sysfs", "devpts", "devtmpfs", "efivarfs",
		"cgroup", "cgroup2", "mqueue", "hugetlbfs", "ramfs",
		"securityfs", "debugfs", "tracefs", "configfs", "fusectl",
		"pstore", "bpf", "overlay", "autofs", "binfmt_misc":
		return true
	default:
		return false
	}
}

func buildMountDriftIssues(rawLine, mountpoint, fstype string, cfgOpts []string, live rules.MountInfoEntry) []rules.ValidationIssue {
	liveOpts := make([]string, 0, len(live.MountOptions)+len(live.SuperOptions))
	liveOpts = append(liveOpts, live.MountOptions...)
	liveOpts = append(liveOpts, live.SuperOptions...)

	var securityCfg, securityLive []string
	var warnCfg, warnLive []string

	// Read-only vs read-write
	if hasRO, ambRO := explicitPairOption(cfgOpts, "ro", "rw"); !ambRO {
		liveRO := hasExactOption(liveOpts, "ro")
		liveRW := hasExactOption(liveOpts, "rw")
		if hasRO && (liveRW || !liveRO) {
			securityCfg = append(securityCfg, "ro")
			securityLive = append(securityLive, "rw")
		} else if !hasRO && hasExactOption(cfgOpts, "rw") && liveRO && !liveRW {
			warnCfg = append(warnCfg, "rw")
			warnLive = append(warnLive, "ro")
		}
	}

	// Execution / suid / device-node hardening
	for _, pair := range [][2]string{
		{"noexec", "exec"},
		{"nosuid", "suid"},
		{"nodev", "dev"},
	} {
		restrictive, permissive := pair[0], pair[1]
		if configured, amb := explicitPairOption(cfgOpts, restrictive, permissive); !amb && configured {
			if !hasExactOption(liveOpts, restrictive) {
				securityCfg = append(securityCfg, restrictive)
				securityLive = append(securityLive, permissive+" enabled (missing "+restrictive+")")
			}
		}
	}

	// FAT mask and owner semantics (vfat, fat, msdos)
	if isFATFSType(fstype) || isFATFSType(live.FSType) {
		secC, secL, wrnC, wrnL := compareFATMountOptions(cfgOpts, liveOpts)
		securityCfg = append(securityCfg, secC...)
		securityLive = append(securityLive, secL...)
		warnCfg = append(warnCfg, wrnC...)
		warnLive = append(warnLive, wrnL...)
	}

	// Non-security explicit behavioral flags
	for _, pair := range [][2]string{
		{"noatime", "atime"},
		{"sync", "async"},
		{"dirsync", "nodirsync"},
	} {
		flag, inverse := pair[0], pair[1]
		if configured, amb := explicitPairOption(cfgOpts, flag, inverse); !amb && configured {
			if !hasExactOption(liveOpts, flag) {
				warnCfg = append(warnCfg, flag)
				warnLive = append(warnLive, "missing "+flag)
			}
		}
	}

	if len(securityCfg) == 0 && len(warnCfg) == 0 {
		return nil
	}

	allCfg := append(append([]string(nil), securityCfg...), warnCfg...)
	allLive := append(append([]string(nil), securityLive...), warnLive...)
	level := rules.IssueLevelWarning
	if len(securityCfg) > 0 {
		level = rules.IssueLevelSecurity
	}

	return []rules.ValidationIssue{{
		Message: fmt.Sprintf("%s: configured mount options are not active (configured: %s; effective: %s; suggestion: remount %s or reboot to apply the new fstab options)",
			mountpoint, strings.Join(allCfg, ","), strings.Join(allLive, ","), mountpoint),
		Line:  rawLine,
		Level: level,
	}}
}

func compareFATMountOptions(cfgOpts, liveOpts []string) (secCfg, secLive, warnCfg, warnLive []string) {
	cfgF, cfgD, cfgUID, cfgGID, cfgExplicit, cfgOK := rules.EffectiveFATMasks(cfgOpts)
	liveF, liveD, liveUID, liveGID, _, liveOK := rules.EffectiveFATMasks(liveOpts)
	if !cfgOK || !liveOK {
		return nil, nil, nil, nil
	}

	if cfgExplicit && (cfgF != liveF || cfgD != liveD) {
		cfgDesc := formatConfiguredFATMasks(cfgOpts, cfgF, cfgD)
		liveDesc := fmt.Sprintf("fmask=%s,dmask=%s", rules.FormatOctalMask(liveF), rules.FormatOctalMask(liveD))
		// A 1 bit in mask suppresses access; a bit set in cfg but clear in live means live is more permissive.
		if (cfgF&^liveF) != 0 || (cfgD&^liveD) != 0 {
			secCfg = append(secCfg, cfgDesc)
			secLive = append(secLive, liveDesc)
		} else {
			warnCfg = append(warnCfg, cfgDesc)
			warnLive = append(warnLive, liveDesc)
		}
	}

	if cfgUID != nil && liveUID != nil && *cfgUID != *liveUID {
		secCfg = append(secCfg, fmt.Sprintf("uid=%d", *cfgUID))
		secLive = append(secLive, fmt.Sprintf("uid=%d", *liveUID))
	}
	if cfgGID != nil && liveGID != nil && *cfgGID != *liveGID {
		secCfg = append(secCfg, fmt.Sprintf("gid=%d", *cfgGID))
		secLive = append(secLive, fmt.Sprintf("gid=%d", *liveGID))
	}
	return secCfg, secLive, warnCfg, warnLive
}

func formatConfiguredFATMasks(cfgOpts []string, fmask, dmask uint16) string {
	if fmask == dmask && hasOptionPrefix(cfgOpts, "umask=") && !hasOptionPrefix(cfgOpts, "fmask=") && !hasOptionPrefix(cfgOpts, "dmask=") {
		return "umask=" + rules.FormatOctalMask(fmask)
	}
	return fmt.Sprintf("fmask=%s,dmask=%s", rules.FormatOctalMask(fmask), rules.FormatOctalMask(dmask))
}

func explicitPairOption(opts []string, target, opposite string) (present bool, ambiguous bool) {
	seenTarget := false
	seenOpp := false
	for _, opt := range opts {
		if opt == target {
			seenTarget = true
		} else if opt == opposite {
			seenOpp = true
		}
	}
	if seenTarget && seenOpp {
		return false, true
	}
	return seenTarget, false
}

func hasExactOption(opts []string, target string) bool {
	return slices.Contains(opts, target)
}

func hasOptionPrefix(opts []string, prefix string) bool {
	for _, opt := range opts {
		if strings.HasPrefix(opt, prefix) {
			return true
		}
	}
	return false
}

func optionValue(opts []string, key string) (string, bool) {
	prefix := key + "="
	for _, opt := range opts {
		if val, ok := strings.CutPrefix(opt, prefix); ok {
			return val, true
		}
	}
	return "", false
}

func isFATFSType(fstype string) bool {
	switch strings.ToLower(fstype) {
	case "vfat", "fat", "msdos":
		return true
	default:
		return false
	}
}
