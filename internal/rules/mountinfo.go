package rules

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	maxMountInfoBytes     = 8 * 1024 * 1024
	maxMountInfoLineBytes = 64 * 1024
	maxMountInfoLines     = 16384
)

// MountInfoEntry represents one parsed record from Linux /proc/self/mountinfo.
type MountInfoEntry struct {
	MountID        int
	ParentID       int
	MajorMinor     string
	Root           string
	MountPoint     string
	MountOptions   []string
	OptionalFields []string
	FSType         string
	MountSource    string
	SuperOptions   []string
}

// MountInfoProvider reports active Linux kernel mounts from mountinfo.
// A missing provider or error represents unknown mount state rather than an
// unmounted host.
type MountInfoProvider interface {
	GetMountInfo() ([]MountInfoEntry, error)
}

// GetMountInfo queries mountinfo from api if it implements MountInfoProvider.
func GetMountInfo(api API) ([]MountInfoEntry, error) {
	if p, ok := api.(MountInfoProvider); ok {
		return p.GetMountInfo()
	}
	return nil, fmt.Errorf("mountinfo unavailable")
}

// CachedMountInfo returns memoized mountinfo observations for the current
// validation context.
func CachedMountInfo(ctx context.Context, api API) ([]MountInfoEntry, error) {
	if c := CacheFromContext(ctx); c != nil {
		if v, ok := c.Get("proc_mountinfo_error"); ok {
			if err, ok := v.(error); ok && err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("%v", v)
		}
		if v, ok := c.Get("proc_mountinfo"); ok {
			if entries, ok := v.([]MountInfoEntry); ok {
				return entries, nil
			}
			return nil, fmt.Errorf("invalid cache type for proc_mountinfo")
		}
		entries, err := GetMountInfo(api)
		if err != nil {
			c.Set("proc_mountinfo_error", err)
			return nil, err
		}
		c.Set("proc_mountinfo", entries)
		return entries, nil
	}
	return GetMountInfo(api)
}

// GetMountInfo reads and parses /proc/self/mountinfo using ActualFS's OSProvider.
func (a ActualFS) GetMountInfo() ([]MountInfoEntry, error) {
	f, err := a.getOS().Open("/proc/self/mountinfo")
	if err != nil {
		return nil, fmt.Errorf("open /proc/self/mountinfo: %w", err)
	}
	defer func() { _ = f.Close() }()
	entries, err := ParseMountInfo(f)
	if err != nil {
		return nil, fmt.Errorf("parse /proc/self/mountinfo: %w", err)
	}
	return entries, nil
}

// GetMountInfo returns cached or mock-FS mountinfo entries without ever falling
// back to the live host kernel.
func (c *CacheFS) GetMountInfo() ([]MountInfoEntry, error) {
	if c.Cache != nil {
		if v, ok := c.Cache.Get("proc_mountinfo_error"); ok {
			if err, ok := v.(error); ok && err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("%v", v)
		}
		if v, ok := c.Cache.Get("proc_mountinfo"); ok {
			if entries, ok := v.([]MountInfoEntry); ok {
				return entries, nil
			}
			return nil, fmt.Errorf("invalid cache type for proc_mountinfo")
		}
	}
	if c.FS != nil {
		f, err := c.FS.Open("proc/self/mountinfo")
		if err == nil {
			defer func() { _ = f.Close() }()
			entries, parseErr := ParseMountInfo(f)
			if parseErr != nil {
				if c.Cache != nil {
					c.Cache.Set("proc_mountinfo_error", parseErr)
				}
				return nil, parseErr
			}
			if c.Cache != nil {
				c.Cache.Set("proc_mountinfo", entries)
			}
			return entries, nil
		}
		if c.OfflineReplay {
			err = fmt.Errorf("offline replay: mountinfo unavailable: %w", err)
		} else {
			err = fmt.Errorf("open mountinfo fixture: %w", err)
		}
		if c.Cache != nil {
			c.Cache.Set("proc_mountinfo_error", err)
		}
		return nil, err
	}
	if c.OfflineReplay {
		return nil, errors.New("offline replay: mountinfo unavailable")
	}
	return nil, errors.New("mountinfo unavailable")
}

// ParseMountInfo parses bounded /proc/self/mountinfo text into MountInfoEntry records.
func ParseMountInfo(r io.Reader) ([]MountInfoEntry, error) {
	limited := io.LimitReader(r, maxMountInfoBytes+1)
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 0, 4096), maxMountInfoLineBytes)

	var entries []MountInfoEntry
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		if lineNum > maxMountInfoLines {
			return nil, fmt.Errorf("mountinfo exceeds %d lines", maxMountInfoLines)
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		entry, err := parseMountInfoLine(line, lineNum)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan mountinfo: %w", err)
	}
	// If the stream reached the sentinel byte past maxMountInfoBytes, reject truncation.
	var extra [1]byte
	if n, _ := limited.Read(extra[:]); n > 0 {
		return nil, fmt.Errorf("mountinfo exceeds %d bytes", maxMountInfoBytes)
	}
	return entries, nil
}

func parseMountInfoLine(line string, lineNum int) (MountInfoEntry, error) {
	fields := strings.Fields(line)
	sep := -1
	for i, f := range fields {
		if f == "-" {
			sep = i
			break
		}
	}
	if sep < 6 {
		return MountInfoEntry{}, fmt.Errorf("mountinfo line %d: missing '-' separator or insufficient prefix fields", lineNum)
	}
	after := fields[sep+1:]
	if len(after) != 3 {
		return MountInfoEntry{}, fmt.Errorf("mountinfo line %d: expected 3 fields after '-', got %d", lineNum, len(after))
	}

	mountID, err := strconv.Atoi(fields[0])
	if err != nil {
		return MountInfoEntry{}, fmt.Errorf("mountinfo line %d: invalid mount ID %q: %w", lineNum, fields[0], err)
	}
	parentID, err := strconv.Atoi(fields[1])
	if err != nil {
		return MountInfoEntry{}, fmt.Errorf("mountinfo line %d: invalid parent ID %q: %w", lineNum, fields[1], err)
	}
	if !validMajorMinor(fields[2]) {
		return MountInfoEntry{}, fmt.Errorf("mountinfo line %d: invalid major:minor %q", lineNum, fields[2])
	}

	root := unescapeMountInfoField(fields[3])
	mountPoint := unescapeMountInfoField(fields[4])
	fsType := unescapeMountInfoField(after[0])
	mountSource := unescapeMountInfoField(after[1])

	var optional []string
	if sep > 6 {
		optional = append([]string(nil), fields[6:sep]...)
	}

	return MountInfoEntry{
		MountID:        mountID,
		ParentID:       parentID,
		MajorMinor:     fields[2],
		Root:           root,
		MountPoint:     mountPoint,
		MountOptions:   SplitOptions(fields[5]),
		OptionalFields: optional,
		FSType:         fsType,
		MountSource:    mountSource,
		SuperOptions:   SplitOptions(after[2]),
	}, nil
}

func validMajorMinor(s string) bool {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return false
	}
	_, errA := strconv.Atoi(parts[0])
	_, errB := strconv.Atoi(parts[1])
	return errA == nil && errB == nil
}

func unescapeMountInfoField(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && isOctalDigit(s[i+1]) && isOctalDigit(s[i+2]) && isOctalDigit(s[i+3]) {
			v := (s[i+1]-'0')*64 + (s[i+2]-'0')*8 + (s[i+3] - '0')
			b.WriteByte(v)
			i += 3
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isOctalDigit(c byte) bool {
	return c >= '0' && c <= '7'
}

// EffectiveFATMasks resolves effective FAT fmask, dmask, uid, and gid values
// from mount options. When no mask option is specified, the Linux default of
// 0022 is returned with explicitMask=false. Malformed numeric values return
// ok=false so callers treat unknown semantics conservatively.
func EffectiveFATMasks(opts []string) (fmask, dmask uint16, uid, gid *int, explicitMask bool, ok bool) {
	fmask = 0o022
	dmask = 0o022
	for _, opt := range opts {
		k, v, hasEq := strings.Cut(opt, "=")
		if !hasEq {
			continue
		}
		switch k {
		case "umask":
			m, valid := parseOctalPerm(v)
			if !valid {
				return 0, 0, nil, nil, false, false
			}
			fmask, dmask = m, m
			explicitMask = true
		case "fmask":
			m, valid := parseOctalPerm(v)
			if !valid {
				return 0, 0, nil, nil, false, false
			}
			fmask = m
			explicitMask = true
		case "dmask":
			m, valid := parseOctalPerm(v)
			if !valid {
				return 0, 0, nil, nil, false, false
			}
			dmask = m
			explicitMask = true
		case "uid":
			id, err := strconv.Atoi(v)
			if err != nil || id < 0 {
				return 0, 0, nil, nil, false, false
			}
			uid = &id
		case "gid":
			id, err := strconv.Atoi(v)
			if err != nil || id < 0 {
				return 0, 0, nil, nil, false, false
			}
			gid = &id
		}
	}
	return fmask, dmask, uid, gid, explicitMask, true
}

func parseOctalPerm(s string) (uint16, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if !isOctalDigit(s[i]) {
			return 0, false
		}
	}
	v, err := strconv.ParseUint(s, 8, 16)
	if err != nil || v > 0o777 {
		return 0, false
	}
	return uint16(v), true
}

// FormatOctalMask formats a permission mask as a four-digit octal string.
func FormatOctalMask(m uint16) string {
	return fmt.Sprintf("%04o", m)
}
