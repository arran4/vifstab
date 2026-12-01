package txtar

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/arran4/vifstab/internal/rules"
)

// One mapping handles inventory identities, fstab references and observation
// keys. Namespaces prevent e.g. a label and a path with equal text colliding.
type redactor struct{ values map[string]string }

func newRedactor() *redactor { return &redactor{values: map[string]string{}} }
func (r *redactor) token(kind, value string) string {
	if value == "" {
		return ""
	}
	key := kind + ":" + value
	if s, ok := r.values[key]; ok {
		return s
	}
	s := fmt.Sprintf("sanitized-%s-%d", kind, len(r.values)+1)
	if kind == "uuid" || kind == "partuuid" {
		s = fmt.Sprintf("00000000-0000-0000-0000-%012d", len(r.values)+1)
	}
	r.values[key] = s
	return s
}
func decodeEscapes(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			start, base := i+1, 8
			if s[i+1] == 'x' {
				start, base = i+2, 16
			}
			end := i + 4
			if n, err := strconv.ParseUint(s[start:end], base, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
func (r *redactor) identity(kind, value string) string {
	value = strings.Trim(value, `"'`)
	if kind == "uuid" || kind == "partuuid" {
		value = strings.ToLower(value)
	}
	if kind == "label" || kind == "partlabel" {
		value = decodeEscapes(value)
	}
	return r.token(kind, value)
}
func (r *redactor) reference(ref string) string {
	resolved := rules.ResolveDevicePath(ref)
	if resolved != ref {
		key, _, _ := strings.Cut(ref, "=")
		return strings.ToUpper(strings.TrimSpace(key)) + "=" + r.alias(resolved)
	}
	if strings.HasPrefix(ref, "/dev/disk/by-") {
		dir, _, ok := strings.Cut(strings.TrimPrefix(ref, "/dev/disk/by-"), "/")
		if ok {
			return "/dev/disk/by-" + dir + "/" + r.alias(ref)
		}
	}
	if strings.HasPrefix(ref, "/dev/mapper/") {
		return "/dev/mapper/" + r.token("device", ref)
	}
	if strings.HasPrefix(ref, "/dev/") {
		return "/dev/" + r.token("device", ref)
	}
	if strings.HasPrefix(ref, "//") {
		return "//" + r.token("network", ref) + "/share"
	}
	if strings.Contains(ref, ":/") {
		return r.token("network", ref) + ":/export"
	}
	if strings.HasPrefix(ref, "/") {
		return r.path(ref)
	}
	switch ref {
	case "", "none", "tmpfs", "proc", "sysfs", "devtmpfs", "devpts", "ramfs", "overlay", "swap", "cgroup", "cgroup2", "autofs", "securityfs", "debugfs", "tracefs", "mqueue", "hugetlbfs":
		return ref
	}
	return r.token("source", ref)
}
func (r *redactor) alias(ref string) string {
	tail := strings.TrimPrefix(ref, "/dev/disk/by-")
	kind, value, ok := strings.Cut(tail, "/")
	if !ok {
		return r.token("alias", ref)
	}
	return r.identity(kind, value)
}
func (r *redactor) path(p string) string {
	// Public role paths affect partition-role and system-fstab validation and contain no personal data.
	switch p {
	case "", "/", "/boot", "/efi", "/boot/efi", "/etc/fstab", "none":
		return p
	}
	if strings.HasPrefix(p, "/dev/") {
		return r.reference(p)
	}
	if strings.HasPrefix(p, "/") {
		return "/" + r.token("path", decodeEscapes(p))
	}
	return r.token("path", decodeEscapes(p))
}

var versionPattern = regexp.MustCompile(`(?:Linux version )?(\d+\.\d+(?:\.\d+)?)`)

func (r *redactor) kernel(s string) string {
	match := versionPattern.FindStringSubmatch(s)
	if len(match) == 2 {
		return "Linux version " + match[1]
	}
	return ""
}

// Numeric values and a small set of non-identifying option enums retain their
// syntax. Every other value is pseudonymized, including unknown option values.
var publicValueOptions = map[string]bool{
	"vers": true, "nfsvers": true, "minorversion": true, "rsize": true, "wsize": true,
	"bsize": true, "timeo": true, "retrans": true, "actimeo": true, "port": true,
	"mode": true, "umask": true, "fmask": true, "dmask": true, "dmode": true, "fmode": true,
	"compress": true, "compress-force": true, "discard": true, "cache": true, "data": true,
	"commit": true, "subvolid": true, "max_inline": true, "thread_pool": true,
	"metadata_ratio": true, "barrier": true, "size": true, "nr_inodes": true,
	"index": true, "metacopy": true, "redirect_dir": true, "uuid": true, "xino": true,
	"nfs_export": true, "verity": true, "fsync": true, "iocharset": true,
}
var safeOptionValue = regexp.MustCompile(`^(?:[0-9]+(?:\.[0-9]+)*|[0-9]+[kKmMgGtT]?|async|sync|strict|loose|none|always|never|auto|ordered|writeback|journal|on|off|yes|no|zstd(?::[0-9]+)?|lzo|zlib(?::[0-9]+)?|gzip|lz4)$`)

// publicBareOptions enumerates well-known mount flags without '=' values so
// unknown identifying bare tokens are pseudonymized.
var publicBareOptions = map[string]bool{
	"defaults": true, "ro": true, "rw": true, "noatime": true, "atime": true,
	"relatime": true, "nodiratime": true, "strictatime": true, "lazytime": true,
	"noexec": true, "exec": true, "nosuid": true, "suid": true, "nodev": true, "dev": true,
	"sync": true, "async": true, "dirsync": true, "auto": true, "noauto": true,
	"user": true, "nouser": true, "users": true, "owner": true, "group": true,
	"nofail": true, "_netdev": true, "discard": true, "nodiscard": true,
	"compress": true, "ssd": true, "nossd": true, "bind": true, "rbind": true,
	"remount": true, "sw": true, "acl": true, "noacl": true, "user_xattr": true,
	"nouser_xattr": true, "barrier": true, "nobarrier": true, "iversion": true,
	"noiversion": true, "mand": true, "nomand": true, "silent": true, "loud": true,
	"bg": true, "fg": true, "hard": true, "soft": true, "intr": true, "nointr": true,
	"tcp": true, "udp": true, "nolock": true, "lock": true, "posix": true, "utf8": true,
	"flush": true, "quiet": true, "showexec": true, "allow_other": true, "allow_root": true,
	"default_permissions": true, "nonempty": true, "auto_unmount": true, "big_writes": true,
	"direct_io": true, "kernel_cache": true, "auto_cache": true, "nouuid": true,
	"norecovery": true, "inode64": true, "space_cache": true, "autodefrag": true,
	"degraded": true, "recovery": true, "skip_balance": true, "clear_cache": true,
	"nospace_cache": true, "enospc_debug": true, "flock": true, "noflock": true,
	"localflock": true, "user_fid2path": true, "nouser_fid2path": true, "always_ping": true,
	"lazystatfs": true, "nolazystatfs": true, "verbose": true, "noverbose": true,
	"nosvc": true, "nomgs": true, "abort_recov": true, "noscrub": true, "directio": true,
	"reverse": true, "aessiv": true, "fusedebug": true, "sharedstorage": true,
}

var publicFSTypes = map[string]bool{
	"ext2": true, "ext3": true, "ext4": true, "xfs": true, "btrfs": true, "f2fs": true,
	"vfat": true, "fat": true, "msdos": true, "exfat": true, "ntfs": true, "ntfs3": true, "ntfs-3g": true,
	"udf": true, "iso9660": true, "squashfs": true, "jfs": true, "nilfs2": true, "reiserfs": true, "reiser4": true,
	"swap": true, "tmpfs": true, "devtmpfs": true, "ramfs": true, "rootfs": true,
	"proc": true, "sysfs": true, "devpts": true, "cgroup": true, "cgroup2": true, "overlay": true,
	"fuse": true, "fuseblk": true, "fuse.sshfs": true, "fuse.gocryptfs": true, "fuse.encfs": true,
	"fuse.rclone": true, "fuse.s3fs": true, "fuse.mergerfs": true, "fuse.gcsfuse": true, "fuse.glusterfs": true, "fuse.ntfs-3g": true,
	"sshfs": true, "gocryptfs": true, "ecryptfs": true, "encfs": true, "rclone": true, "s3fs": true, "mergerfs": true,
	"cifs": true, "smb3": true, "nfs": true, "nfs4": true, "ceph": true, "9p": true, "virtiofs": true, "hostfs": true, "vboxsf": true,
	"zfs": true, "lustre": true, "glusterfs": true, "beegfs": true, "gpfs": true, "vxfs": true, "openafs": true,
	"afs": true, "coda": true, "gfs2": true, "ocfs2": true, "orangefs": true, "ksmbd": true,
	"autofs": true, "securityfs": true, "debugfs": true, "tracefs": true, "mqueue": true, "hugetlbfs": true,
	"efivarfs": true, "configfs": true, "pstore": true, "bpf": true, "binfmt_misc": true, "rpc_pipefs": true,
	"selinuxfs": true, "smackfs": true, "resctrl": true, "nsfs": true, "zonefs": true, "erofs": true,
	"minix": true, "bfs": true, "befs": true, "hfs": true, "hfsplus": true, "hpfs": true,
	"adfs": true, "affs": true, "efs": true, "ufs": true, "sysv": true, "omfs": true,
	"qnx4": true, "qnx6": true, "jffs2": true, "ubifs": true, "cramfs": true, "romfs": true,
	"apfs": true, "bcachefs": true, "none": true, "auto": true, "ignore": true, "bind": true,
}

func isASCIIUint(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func (r *redactor) redactAccountValue(val string) string {
	switch strings.ToLower(val) {
	case "ignore", "forget":
		return val
	}
	if n, err := strconv.ParseInt(val, 10, 64); err == nil && rules.ValidLinuxAccountID(n) {
		return r.account(val)
	}
	return r.token("account", val)
}

func (r *redactor) options(s string) string {
	opts := rules.SplitOptions(s)
	for i, opt := range opts {
		key, val, has := strings.Cut(opt, "=")
		low := strings.ToLower(key)
		if !has {
			if !publicBareOptions[low] && !strings.HasPrefix(low, "x-systemd.") {
				opts[i] = r.token("option", opt)
			}
			continue
		}
		switch low {
		case "uid", "gid", "dfltuid", "dfltgid", "resuid", "resgid", "fsuid", "fsgid", "cruid", "backupuid", "backupgid":
			val = r.redactAccountValue(val)
		case "force_owner":
			if u, g, ok := strings.Cut(val, ":"); ok {
				val = r.redactAccountValue(u) + ":" + r.redactAccountValue(g)
			} else {
				val = r.redactAccountValue(val)
			}
		case "device", "logdev", "rtdev", "journal_dev":
			val = r.reference(val)
		case "credentials", "cred", "secretfile", "keyfile", "password", "password2", "passwd", "pass", "username", "user", "user2", "domain", "workgroup", "secret", "sec", "addr", "ip", "servern", "clientaddr", "unc", "prefixpath", "context", "fscontext", "rootcontext", "defcontext":
			val = r.path(val)
		case "lowerdir", "lowerdir+", "datadir+":
			paths := strings.Split(val, ":")
			for j, p := range paths {
				paths[j] = r.path(p)
			}
			val = strings.Join(paths, ":")
		case "upperdir", "workdir", "subvol":
			val = r.path(val)
		default:
			if strings.HasPrefix(val, "/") {
				val = r.path(val)
			} else if !publicValueOptions[low] || !safeOptionValue.MatchString(val) {
				val = r.token("option", val)
			}
		}
		opts[i] = key + "=" + val
	}
	return strings.Join(opts, ",")
}
func (r *redactor) account(s string) string {
	// Keep UID/GID observations linked while hiding local account IDs. Root is a
	// public semantic identity; other IDs use a separate deterministic namespace.
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && rules.ValidLinuxAccountID(n) {
		s = strconv.FormatInt(n, 10)
	}
	if s == "0" {
		return s
	}
	key := "account:" + s
	if v, ok := r.values[key]; ok {
		return v
	}
	v := strconv.Itoa(60000 + len(r.values))
	r.values[key] = v
	return v
}
func (r *redactor) fstab(b []byte) []byte {
	var out strings.Builder
	lines := strings.Split(string(b), "\n")
	for i, line := range lines {
		if i == len(lines)-1 && line == "" {
			break
		}
		f := strings.Fields(line)
		switch {
		case strings.HasPrefix(strings.TrimSpace(line), "#"):
			out.WriteString("# <sanitized-comment>")
		case len(f) == 0:
		case len(f) < 2:
			out.WriteString("sanitized-malformed-line")
		default:
			commentIdx := -1
			for j := 1; j < len(f); j++ {
				if strings.HasPrefix(f[j], "#") {
					commentIdx = j
					break
				}
			}
			limit := len(f)
			if commentIdx >= 0 {
				limit = commentIdx
			}
			f[0] = r.reference(f[0])
			if limit > 1 {
				f[1] = r.path(f[1])
			}
			if limit > 2 && !publicFSTypes[f[2]] {
				f[2] = r.token("fstype", f[2])
			}
			if limit > 3 {
				f[3] = r.options(f[3])
			}
			if limit > 4 && !isASCIIUint(f[4]) {
				f[4] = r.token("dump", f[4])
			}
			if limit > 5 && !isASCIIUint(f[5]) {
				f[5] = r.token("pass", f[5])
			}
			// Malformed extra fields and inline comments can contain private data.
			for j := 6; j < limit; j++ {
				f[j] = r.token("extra", f[j])
			}
			if commentIdx >= 0 {
				f[commentIdx] = "#<sanitized-comment>"
				for j := commentIdx + 1; j < len(f); j++ {
					f[j] = r.token("comment", f[j])
				}
			}
			out.WriteString(strings.Join(f, " "))
		}
		out.WriteByte('\n')
	}
	return []byte(out.String())
}
func (r *redactor) inventory(inv rules.BlockDeviceInventory) rules.BlockDeviceInventory {
	out := inv
	out.Devices = make([]rules.BlockDevice, len(inv.Devices))
	out.Diagnostics = make([]rules.BlockDeviceDiagnostic, len(inv.Diagnostics))
	for i, d := range inv.Devices {
		d.Path = r.reference(d.Path)
		d.UUID = r.identity("uuid", d.UUID)
		d.PartUUID = r.identity("partuuid", d.PartUUID)
		d.Label = r.identity("label", d.Label)
		d.DeviceID = r.token("device-id", d.DeviceID)
		d.SysfsName = r.token("sysfs", d.SysfsName)
		aliases := make([]string, len(d.Aliases))
		for j, a := range d.Aliases {
			aliases[j] = r.reference(a)
		}
		d.Aliases = aliases
		mounts := make([]string, len(d.MountPoints))
		for j, m := range d.MountPoints {
			mounts[j] = r.path(m)
		}
		d.MountPoints = mounts
		out.Devices[i] = d
	}
	for i := range out.Diagnostics {
		out.Diagnostics[i] = rules.BlockDeviceDiagnostic{Source: "metadata", Error: "capture metadata unavailable (details redacted)"}
	}
	return out
}
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
func (r *redactor) observations(o Observations) Observations {
	out := o
	out.TargetPath = r.path(o.TargetPath)
	out.Files = map[string]rules.ExistState{}
	for _, k := range sortedKeys(o.Files) {
		out.Files[r.path(k)] = o.Files[k]
	}
	out.Blocks = map[string]rules.ExistState{}
	for _, k := range sortedKeys(o.Blocks) {
		out.Blocks[r.reference(k)] = o.Blocks[k]
	}
	out.Users = map[string]rules.ExistState{}
	for _, k := range sortedKeys(o.Users) {
		out.Users[r.account(k)] = o.Users[k]
	}
	out.Groups = map[string]rules.ExistState{}
	for _, k := range sortedKeys(o.Groups) {
		out.Groups[r.account(k)] = o.Groups[k]
	}
	out.Resolved = map[string]string{}
	for _, k := range sortedKeys(o.Resolved) {
		out.Resolved[r.reference(k)] = r.reference(o.Resolved[k])
	}
	if len(o.FileInfo) > 0 {
		out.FileInfo = make(map[string]RecordedFileInfo, len(o.FileInfo))
		for _, k := range sortedKeys(o.FileInfo) {
			info := o.FileInfo[k]
			if info.UID != nil {
				if redUID, err := strconv.Atoi(r.account(strconv.Itoa(*info.UID))); err == nil {
					info.UID = &redUID
				}
			}
			if info.GID != nil {
				if redGID, err := strconv.Atoi(r.account(strconv.Itoa(*info.GID))); err == nil {
					info.GID = &redGID
				}
			}
			info.ResolvedPath = r.path(info.ResolvedPath)
			info.SystemFstabResolved = r.path(info.SystemFstabResolved)
			out.FileInfo[r.path(k)] = info
		}
	}
	if out.InventoryError != "" {
		out.InventoryError = "capture inventory unavailable (details redacted)"
	}
	if out.FilesystemError != "" {
		out.FilesystemError = "capture filesystem support unavailable (details redacted)"
	}
	return out
}
