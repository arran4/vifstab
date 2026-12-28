package editor

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"syscall"

	"github.com/arran4/vifstab/internal/config"
)

type Chowner interface {
	Chown(name string, uid, gid int) error
}

type TempFileChowner interface {
	Chown(uid, gid int) error
}

type XattrHandler interface {
	Getxattr(path, name string) ([]byte, error)
	Setxattr(path, name string, value []byte) error
	Listxattr(path string) ([]string, error)
}

type XattrRemover interface {
	Removexattr(path, name string) error
}

type TargetMetadata struct {
	Mode              os.FileMode
	UID               int
	GID               int
	HasUID            bool
	HasGID            bool
	Xattrs            map[string][]byte
	XattrsObserved    bool
	XattrsUnsupported bool
	XattrErr          error
	HasXattrProvider  bool
}

func extractUIDGID(info os.FileInfo) (int, int, bool) {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return int(stat.Uid), int(stat.Gid), true
	}
	if ms, ok := info.(interface{ MockSys() (int, int, bool) }); ok {
		return ms.MockSys()
	}
	return 0, 0, false
}

func isXattrUnsupported(err error) bool {
	return errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EOPNOTSUPP)
}

func shouldCopyXattr(name string) bool {
	// Skip content-bound integrity/capability attributes rather than blindly
	// copying stale hashes or capabilities onto a newly written file.
	switch name {
	case "security.ima", "security.evm", "security.capability", "security.fsverity":
		return false
	}
	if strings.HasPrefix(name, "security.ima.") || strings.HasPrefix(name, "security.evm.") {
		return false
	}
	return true
}

func extractTargetMetadata(path string, info os.FileInfo, fsLayer FS) TargetMetadata {
	meta := TargetMetadata{
		Mode: info.Mode(),
	}
	if uid, gid, has := extractUIDGID(info); has {
		meta.UID = uid
		meta.GID = gid
		meta.HasUID = true
		meta.HasGID = true
	}

	if xh, ok := fsLayer.(XattrHandler); ok {
		meta.HasXattrProvider = true
		attrs, err := xh.Listxattr(path)
		if err != nil {
			if isXattrUnsupported(err) {
				meta.XattrsUnsupported = true
			} else {
				meta.XattrErr = fmt.Errorf("failed to list extended attributes on %q: %w", path, err)
			}
		} else {
			meta.XattrsObserved = true
			if len(attrs) > 0 {
				meta.Xattrs = make(map[string][]byte, len(attrs))
				for _, attr := range attrs {
					if !shouldCopyXattr(attr) {
						continue
					}
					val, err := xh.Getxattr(path, attr)
					if err != nil {
						meta.XattrErr = fmt.Errorf("failed to read extended attribute %q on %q: %w", attr, path, err)
						break
					}
					meta.Xattrs[attr] = val
				}
			}
		}
	}
	return meta
}

func applyAndVerifyMetadata(tmpPath string, tmpDest TempFile, meta TargetMetadata, policy config.MetadataPolicy, fsLayer FS) ([]string, error) {
	if policy == "" {
		policy = config.MetadataPolicyBestEffort
	}
	if policy == config.MetadataPolicyNone {
		return nil, nil
	}
	if policy != config.MetadataPolicyBestEffort {
		return nil, fmt.Errorf("invalid metadata policy %q; expected best-effort or none", policy)
	}

	var warnings []string

	// 1. Ownership (UID/GID) — skip unnecessary chown if already matching.
	if meta.HasUID && meta.HasGID {
		needChown := true
		if curInfo, statErr := fsLayer.Stat(tmpPath); statErr == nil {
			if curUID, curGID, hasCur := extractUIDGID(curInfo); hasCur && curUID == meta.UID && curGID == meta.GID {
				needChown = false
			}
		}
		if needChown {
			var chownErr error
			chownSupported := false
			if tfc, ok := tmpDest.(TempFileChowner); ok {
				chownSupported = true
				chownErr = tfc.Chown(meta.UID, meta.GID)
			} else if ch, ok := fsLayer.(Chowner); ok {
				chownSupported = true
				chownErr = ch.Chown(tmpPath, meta.UID, meta.GID)
			}
			if chownSupported && chownErr != nil {
				warnings = append(warnings, fmt.Sprintf("failed to preserve destination ownership (%d:%d): %v", meta.UID, meta.GID, chownErr))
			}
		}
	}

	// 2. Mode (including special bits) - applied after chown so setuid/setgid are not cleared
	targetMode := meta.Mode.Perm()
	if meta.Mode&os.ModeSetuid != 0 {
		targetMode |= os.ModeSetuid
	}
	if meta.Mode&os.ModeSetgid != 0 {
		targetMode |= os.ModeSetgid
	}
	if meta.Mode&os.ModeSticky != 0 {
		targetMode |= os.ModeSticky
	}
	if chmodErr := tmpDest.Chmod(targetMode); chmodErr != nil {
		warnings = append(warnings, fmt.Sprintf("failed to preserve destination mode (%04o): %v", targetMode, chmodErr))
	}

	// 3. Best-effort copy of supported extended attributes / ACLs (without stripping inherited security labels)
	copiedXattrs := make(map[string][]byte)
	if meta.XattrErr != nil {
		warnings = append(warnings, meta.XattrErr.Error())
	} else if meta.HasXattrProvider && meta.XattrsObserved && !meta.XattrsUnsupported && len(meta.Xattrs) > 0 {
		xh := fsLayer.(XattrHandler)
		keys := make([]string, 0, len(meta.Xattrs))
		for k := range meta.Xattrs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, attr := range keys {
			if err := xh.Setxattr(tmpPath, attr, meta.Xattrs[attr]); err != nil {
				if !isXattrUnsupported(err) {
					warnings = append(warnings, fmt.Sprintf("failed to preserve extended attribute %q: %v", attr, err))
				}
				continue
			}
			copiedXattrs[attr] = meta.Xattrs[attr]
		}
	}

	// 4. Independent Reverification of observed/copied metadata
	tmpInfo, err := fsLayer.Stat(tmpPath)
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("failed to verify temporary destination metadata: %v", err))
		return warnings, nil
	}

	if tmpInfo.Mode().Perm() != meta.Mode.Perm() {
		warnings = append(warnings, fmt.Sprintf("destination mode preservation mismatch: got %04o, want %04o", tmpInfo.Mode().Perm(), meta.Mode.Perm()))
	}

	origSpecial := meta.Mode & (os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
	gotSpecial := tmpInfo.Mode() & (os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
	if origSpecial != gotSpecial {
		warnings = append(warnings, fmt.Sprintf("destination special mode bits dropped: got %v, want %v", gotSpecial, origSpecial))
	}

	if meta.HasUID && meta.HasGID {
		if gotUID, gotGID, hasGot := extractUIDGID(tmpInfo); hasGot && (gotUID != meta.UID || gotGID != meta.GID) {
			warnings = append(warnings, fmt.Sprintf("destination ownership preservation mismatch: got %d:%d, want %d:%d", gotUID, gotGID, meta.UID, meta.GID))
		}
	}

	if len(copiedXattrs) > 0 {
		xh := fsLayer.(XattrHandler)
		keys := make([]string, 0, len(copiedXattrs))
		for k := range copiedXattrs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			gotVal, getErr := xh.Getxattr(tmpPath, k)
			if getErr != nil {
				warnings = append(warnings, fmt.Sprintf("extended attribute verification failed for %q: %v", k, getErr))
				continue
			}
			if !bytes.Equal(gotVal, copiedXattrs[k]) {
				warnings = append(warnings, fmt.Sprintf("extended attribute verification value mismatch for %q", k))
			}
		}
	}

	return warnings, nil
}
