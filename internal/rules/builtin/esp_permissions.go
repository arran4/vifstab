package builtin

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/arran4/vifstab/internal/rules"
)

const espPartitionTypeGUID = "c12a7328-f81f-11d2-ba4b-00a0c93ec93b"

var espSensitiveRelPaths = []string{
	"loader/random-seed",
	"loader/loader.conf",
	"EFI/keys",
}

// ESPPermissionsRule checks whether a confidently identified EFI System
// Partition exposes permissive FAT file/directory masks when live mount checks
// are explicitly enabled.
type ESPPermissionsRule struct{}

func init() {
	rules.Register(&ESPPermissionsRule{})
}

func (r *ESPPermissionsRule) Name() string {
	return "ESPPermissions"
}

func (r *ESPPermissionsRule) Dependencies() []string {
	return nil
}

func (r *ESPPermissionsRule) Validate(ctx context.Context, api rules.API, entry *rules.FstabEntry) ([]rules.ValidationIssue, error) {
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

	if shouldSkipMountDriftEntry(mountpoint, fstype, cfgOpts) || !isLocalBlockReference(dev) {
		return nil, nil
	}

	var matched *rules.BlockDevice
	if inv, err := api.GetBlockDevices(); err == nil && inv.Available {
		matched = inv.Resolve(dev)
	}

	if !isFATFSType(fstype) && (matched == nil || !isFATFSType(matched.FSType)) {
		return nil, nil
	}

	cleanMP := path.Clean(mountpoint)
	if !isConfidentESP(cleanMP, matched) {
		return nil, nil
	}

	var fmask, dmask uint16
	var ok bool
	confirmedMounted := false

	if mounts, err := rules.CachedMountInfo(ctx, api); err == nil {
		if live, mounted := correlateLiveMount(api, mounts, dev, mountpoint, fstype, cfgOpts); mounted {
			confirmedMounted = true
			liveOpts := make([]string, 0, len(live.MountOptions)+len(live.SuperOptions))
			liveOpts = append(liveOpts, live.MountOptions...)
			liveOpts = append(liveOpts, live.SuperOptions...)
			fmask, dmask, _, _, _, ok = rules.EffectiveFATMasks(liveOpts)
		}
	}
	if !confirmedMounted {
		fmask, dmask, _, _, _, ok = rules.EffectiveFATMasks(cfgOpts)
	}
	if !ok {
		return nil, nil
	}

	worldExposed := (fmask&0o007) != 0o007 || (dmask&0o007) != 0o007
	groupExposed := (fmask&0o070) != 0o070 || (dmask&0o070) != 0o070
	if !worldExposed && !groupExposed {
		return nil, nil
	}

	exposure := "group-accessible"
	if worldExposed {
		exposure = "world-accessible"
	}

	var sensitiveFound []string
	if confirmedMounted {
		for _, rel := range espSensitiveRelPaths {
			candidate := path.Join(cleanMP, rel)
			if api.CheckFileExists(candidate) == rules.FileExists {
				sensitiveFound = append(sensitiveFound, candidate)
			}
		}
	}

	fStr := rules.FormatOctalMask(fmask)
	dStr := rules.FormatOctalMask(dmask)

	if confirmedMounted && len(sensitiveFound) > 0 {
		return []rules.ValidationIssue{{
			Message: fmt.Sprintf("%s is an EFI System Partition mounted %s (effective file mask: %s; effective dir mask: %s; sensitive bootloader state detected: %s; suggestion: restrict ESP host permissions (for example umask=0077 or fmask=0077,dmask=0077))",
				cleanMP, exposure, fStr, dStr, strings.Join(sensitiveFound, ", ")),
			Line:  entry.RawLine,
			Level: rules.IssueLevelSecurity,
		}}, nil
	}

	stateDesc := "configured with permissive masks"
	if confirmedMounted {
		stateDesc = "mounted " + exposure
	}
	return []rules.ValidationIssue{{
		Message: fmt.Sprintf("%s is an EFI System Partition %s (effective file mask: %s; effective dir mask: %s; suggestion: restrict ESP host permissions (for example umask=0077 or fmask=0077,dmask=0077))",
			cleanMP, stateDesc, fStr, dStr),
		Line:  entry.RawLine,
		Level: rules.IssueLevelWarning,
	}}, nil
}

func isConfidentESP(cleanMP string, matched *rules.BlockDevice) bool {
	isESPType := matched != nil && strings.EqualFold(matched.PartType, espPartitionTypeGUID)
	if isESPType {
		return true
	}
	if cleanMP != "/efi" && cleanMP != "/boot/efi" {
		return false
	}
	// If GPT PartType was observed and confirmed non-ESP, do not classify as ESP.
	if matched != nil && matched.PartType != "" {
		return false
	}
	return true
}
