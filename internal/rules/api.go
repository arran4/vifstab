package rules

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type ExistState int

const (
	Exists ExistState = iota
	DoesNotExist
	PermissionDenied
	Unknown
)

type FileExistsResult = ExistState

const (
	FileExists           FileExistsResult = Exists
	FileDoesNotExist     FileExistsResult = DoesNotExist
	FilePermissionDenied FileExistsResult = PermissionDenied
)

type BlockDevice struct {
	Path        string   `json:"path"`
	FSType      string   `json:"fstype"`
	UUID        string   `json:"uuid"`
	Label       string   `json:"label"`
	PartType    string   `json:"parttype"`
	PartUUID    string   `json:"partuuid"`
	MountPoints []string `json:"mountpoints"`
	SysfsName   string   `json:"sysfs_name"`
	DeviceID    string   `json:"device_id"`
	Aliases     []string `json:"aliases"`
	// Layout is optional live diagram enrichment, not part of capture schema v1.
	Layout *BlockLayout `json:"-"`
}

type BlockDeviceDiagnostic struct {
	Source string
	Error  string
}

type BlockDeviceInventory struct {
	Devices     []BlockDevice
	Diagnostics []BlockDeviceDiagnostic
	Available   bool
}

func (inv BlockDeviceInventory) Resolve(ref string) *BlockDevice {
	return findDeviceByPathOrAttr(inv.Devices, ref)
}

type API interface {
	CheckFileExists(path string) FileExistsResult
	CheckBlockDeviceExists(dev string) ExistState
	GetHostKernelVersion() string
	CheckUserExists(uid int) ExistState
	CheckGroupExists(gid int) ExistState
	GetBlockDevices() (BlockDeviceInventory, error)
	ResolveDevicePath(dev string) string
}

// FilesystemSupportProvider reports kernel filesystem support. A missing provider
// or an error means unknown, rather than an empty list of supported filesystems.
type FilesystemSupportProvider interface {
	GetSupportedFilesystems() (map[string]bool, error)
}

func SupportedFilesystems(api API) (map[string]bool, error) {
	if p, ok := api.(FilesystemSupportProvider); ok {
		m, err := p.GetSupportedFilesystems()
		if m != nil || err != nil {
			return m, err
		}
	}
	return nil, fmt.Errorf("filesystem support unavailable")
}

func CachedSupportedFilesystems(ctx context.Context, api API) (map[string]bool, error) {
	if c := CacheFromContext(ctx); c != nil {
		if v, ok := c.Get("proc_filesystems_error"); ok {
			return nil, fmt.Errorf("%v", v)
		}
		if v, ok := c.Get("proc_filesystems"); ok {
			if m, ok := v.(map[string]bool); ok && m != nil {
				return m, nil
			}
			return nil, fmt.Errorf("invalid cache type for proc_filesystems")
		}
		m, err := SupportedFilesystems(api)
		if err == nil {
			c.Set("proc_filesystems", m)
		}
		return m, err
	}
	return SupportedFilesystems(api)
}

func parseFilesystems(f fs.File) (map[string]bool, error) {
	defer func() { _ = f.Close() }()
	m := make(map[string]bool)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) > 0 {
			m[fields[len(fields)-1]] = true
		}
	}
	return m, scanner.Err()
}

func (a ActualFS) GetSupportedFilesystems() (map[string]bool, error) {
	f, err := a.getOS().Open("/proc/filesystems")
	if err != nil {
		return nil, err
	}
	return parseFilesystems(f)
}

func (c *CacheFS) GetSupportedFilesystems() (map[string]bool, error) {
	if c.Cache != nil {
		if v, ok := c.Cache.Get("proc_filesystems_error"); ok {
			return nil, fmt.Errorf("%v", v)
		}
		if v, ok := c.Cache.Get("proc_filesystems"); ok {
			if m, ok := v.(map[string]bool); ok && m != nil {
				return m, nil
			}
		}
	}
	f, err := c.FS.Open("proc/filesystems")
	if err != nil {
		return nil, err
	}
	return parseFilesystems(f)
}

// FileInfoProvider is an optional interface implemented by API providers that
// can observe target fstab file metadata (ownership, permissions, ACLs).
type FileInfoProvider interface {
	GetFileInfo(path string) (FileInfoResult, error)
}

// GetFileInfo returns target file metadata from api when it implements
// FileInfoProvider, or Unknown otherwise.
func GetFileInfo(api API, path string) (FileInfoResult, error) {
	if p, ok := api.(FileInfoProvider); ok {
		return p.GetFileInfo(path)
	}
	return FileInfoResult{State: Unknown}, nil
}

type FileInfoResult struct {
	State               ExistState
	Mode                fs.FileMode
	UID                 *int
	GID                 *int
	HasWriteACL         *bool
	ResolvedPath        string
	IsSymlink           bool
	ParentSymlink       bool
	SystemFstabAlias    bool
	SystemFstabResolved string
	ResolutionState     ExistState
}

// LstatProvider is optionally implemented by OSProvider values that can inspect
// symbolic links without following them.
type LstatProvider interface {
	Lstat(name string) (fs.FileInfo, error)
}

// OSProvider abstracts operating system operations to allow mocking
type OSProvider interface {
	ReadDir(name string) ([]fs.DirEntry, error)
	Open(name string) (fs.File, error)
	ReadFile(name string) ([]byte, error)
	Readlink(name string) (string, error)
	Stat(name string) (fs.FileInfo, error)
}

type defaultOSProvider struct{}

func (defaultOSProvider) ReadDir(name string) ([]fs.DirEntry, error) { return os.ReadDir(name) }
func (defaultOSProvider) Open(name string) (fs.File, error)          { return os.Open(name) }
func (defaultOSProvider) ReadFile(name string) ([]byte, error)       { return os.ReadFile(name) }
func (defaultOSProvider) Readlink(name string) (string, error)       { return os.Readlink(name) }
func (defaultOSProvider) Stat(name string) (fs.FileInfo, error)      { return os.Stat(name) }
func (defaultOSProvider) Lstat(name string) (fs.FileInfo, error)     { return os.Lstat(name) }

type ActualFS struct {
	OS              OSProvider
	IncludeTopology bool // Metadata only; normal validation does not request it.
}

// Provider returns the canonical filesystem/kernel metadata provider.
func (a ActualFS) Provider() OSProvider { return a.getOS() }

func (a ActualFS) getOS() OSProvider {
	if a.OS == nil {
		return defaultOSProvider{}
	}
	return a.OS
}

func (a ActualFS) CheckUserExists(uid int) ExistState {
	return observeAccountFile(a.getOS().Open, "/etc/passwd", uid, true)
}

func (a ActualFS) CheckGroupExists(gid int) ExistState {
	return observeAccountFile(a.getOS().Open, "/etc/group", gid, false)
}

func (a ActualFS) CheckFileExists(path string) FileExistsResult {
	_, err := a.getOS().Stat(path)
	if err == nil {
		return FileExists
	}
	if os.IsPermission(err) {
		return FilePermissionDenied
	}
	if os.IsNotExist(err) {
		return FileDoesNotExist
	}
	return Unknown
}

const systemFstabPath = "/etc/fstab"

type pathResolution struct {
	ResolvedPath  string
	IsSymlink     bool
	ParentSymlink bool
	State         ExistState
}

func classifyOSError(err error) ExistState {
	if os.IsNotExist(err) {
		return DoesNotExist
	}
	if os.IsPermission(err) {
		return PermissionDenied
	}
	return Unknown
}

func splitPathParts(p string) []string {
	raw := strings.Split(filepath.ToSlash(p), "/")
	parts := make([]string, 0, len(raw))
	for _, s := range raw {
		if s == "" || s == "." {
			continue
		}
		parts = append(parts, s)
	}
	return parts
}

func resolvePathWithOS(provider OSProvider, rawPath string) pathResolution {
	if rawPath == "" {
		return pathResolution{State: Unknown}
	}
	lstatProvider, hasLstat := provider.(LstatProvider)
	cur := ""
	if strings.HasPrefix(rawPath, "/") {
		cur = "/"
	}
	queue := splitPathParts(rawPath)
	links := 0
	var isSymlink, parentSymlink bool

	for len(queue) > 0 {
		comp := queue[0]
		queue = queue[1:]
		if comp == ".." {
			if cur == "/" || cur == "" {
				continue
			}
			cur = filepath.Dir(cur)
			continue
		}
		var next string
		if cur == "" {
			next = comp
		} else {
			next = filepath.Join(cur, comp)
		}

		isLink := false
		if hasLstat {
			info, err := lstatProvider.Lstat(next)
			if err != nil {
				return pathResolution{
					ResolvedPath:  next,
					IsSymlink:     isSymlink,
					ParentSymlink: parentSymlink,
					State:         classifyOSError(err),
				}
			}
			isLink = info.Mode()&fs.ModeSymlink != 0
		} else if _, err := provider.Readlink(next); err == nil {
			isLink = true
		}

		if isLink {
			links++
			if links > 40 {
				return pathResolution{
					IsSymlink:     isSymlink,
					ParentSymlink: parentSymlink,
					State:         Unknown,
				}
			}
			target, err := provider.Readlink(next)
			if err != nil {
				return pathResolution{
					ResolvedPath:  next,
					IsSymlink:     isSymlink || len(queue) == 0,
					ParentSymlink: parentSymlink || len(queue) > 0,
					State:         classifyOSError(err),
				}
			}
			if len(queue) == 0 {
				isSymlink = true
			} else {
				parentSymlink = true
			}
			if filepath.IsAbs(target) {
				cur = "/"
			} else if cur == "" {
				cur = "."
			}
			queue = append(splitPathParts(target), queue...)
			continue
		}
		cur = next
	}
	if cur == "" {
		cur = "."
	}
	return pathResolution{
		ResolvedPath:  cur,
		IsSymlink:     isSymlink,
		ParentSymlink: parentSymlink,
		State:         Exists,
	}
}

func (a ActualFS) GetFileInfo(path string) (FileInfoResult, error) {
	provider := a.getOS()
	lookupPath := path
	if a.OS == nil && path != "" && !filepath.IsAbs(path) {
		if abs, err := filepath.Abs(path); err == nil {
			lookupPath = abs
		}
	}

	resolved := resolvePathWithOS(provider, lookupPath)
	statPath := lookupPath
	if resolved.State == Exists && resolved.ResolvedPath != "" {
		statPath = resolved.ResolvedPath
	}

	info, err := provider.Stat(statPath)
	var res FileInfoResult
	if err != nil {
		res = FileInfoResult{
			State:           classifyOSError(err),
			ResolvedPath:    resolved.ResolvedPath,
			IsSymlink:       resolved.IsSymlink,
			ParentSymlink:   resolved.ParentSymlink,
			ResolutionState: resolved.State,
		}
	} else {
		res = FileInfoResult{
			State:           Exists,
			Mode:            info.Mode(),
			ResolvedPath:    resolved.ResolvedPath,
			IsSymlink:       resolved.IsSymlink,
			ParentSymlink:   resolved.ParentSymlink,
			ResolutionState: resolved.State,
		}
		extractOSFileInfo(info, &res)
		if a.OS == nil {
			extractLinuxACL(statPath, &res)
		}
	}

	sysRes := resolvePathWithOS(provider, systemFstabPath)
	if sysRes.ResolvedPath != "" && (sysRes.State == Exists || sysRes.IsSymlink || sysRes.ParentSymlink) {
		res.SystemFstabResolved = sysRes.ResolvedPath
	}

	isLiteralSystem := filepath.IsAbs(lookupPath) && filepath.Clean(lookupPath) == systemFstabPath
	if !isLiteralSystem && res.ResolvedPath != "" {
		if res.ResolvedPath == systemFstabPath ||
			(sysRes.State == Exists && sysRes.ResolvedPath != "" && res.ResolvedPath == sysRes.ResolvedPath) {
			res.SystemFstabAlias = true
		}
	}

	return res, nil
}

func (a ActualFS) CheckBlockDeviceExists(dev string) ExistState {
	if strings.HasPrefix(dev, "/dev/ubd") || strings.HasPrefix(dev, "mtd:") {
		return Exists
	}
	resolvedPath := a.ResolveDevicePath(dev)
	_, err := a.getOS().Stat(resolvedPath)
	if err == nil {
		return Exists
	}
	if os.IsPermission(err) {
		return PermissionDenied
	}
	if os.IsNotExist(err) {
		return DoesNotExist
	}
	return Unknown
}

func (a ActualFS) ResolveDevicePath(dev string) string {
	return ResolveDevicePath(dev)
}

func (a ActualFS) GetBlockDevices() (BlockDeviceInventory, error) {
	osProv := a.getOS()
	devicesByID := make(map[string]*BlockDevice)
	var diagnostics []BlockDeviceDiagnostic
	available := false

	// Helper to get or create device by ID, falling back to path if ID unknown
	getOrCreate := func(deviceID, path string) *BlockDevice {
		if deviceID != "" {
			if dev, ok := devicesByID[deviceID]; ok {
				return dev
			}
		}
		// If we don't have ID, or we didn't find it by ID, fall back to path lookup
		for _, dev := range devicesByID {
			if dev.Path == path {
				// If we now have an ID and it didn't before, update it
				if deviceID != "" && dev.DeviceID == "" {
					dev.DeviceID = deviceID
					devicesByID[deviceID] = dev
				}
				return dev
			}
		}

		dev := &BlockDevice{Path: path, DeviceID: deviceID}
		key := deviceID
		if key == "" {
			key = path // fallback key
		}
		devicesByID[key] = dev
		return dev
	}

	// 1. Establish canonical baseline from sysfs
	entries, err := osProv.ReadDir("/sys/class/block")
	if err == nil {
		available = true
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, "loop") || strings.HasPrefix(name, "ram") || strings.HasPrefix(name, "sr") {
				continue
			}

			deviceID := ""
			if b, err := osProv.ReadFile(filepath.Join("/sys/class/block", name, "dev")); err == nil {
				deviceID = strings.TrimSpace(string(b))
			}

			path := "/dev/" + name
			dev := getOrCreate(deviceID, path)
			dev.SysfsName = name
		}
	} else {
		diagnostics = append(diagnostics, BlockDeviceDiagnostic{Source: "/sys/class/block", Error: err.Error()})
	}

	// 2. Enrich from udev data
	files, err := osProv.ReadDir("/run/udev/data")
	if err == nil {
		for _, file := range files {
			if strings.HasPrefix(file.Name(), "b") {
				majmin := strings.TrimPrefix(file.Name(), "b")

				f, err := osProv.Open(filepath.Join("/run/udev/data", file.Name()))
				if err != nil {
					diagnostics = append(diagnostics, BlockDeviceDiagnostic{Source: "/run/udev/data/" + file.Name(), Error: err.Error()})
					continue
				}
				scanner := bufio.NewScanner(f)
				parttype := ""
				fstype := ""
				devnameStr := ""
				tableType := ""
				for scanner.Scan() {
					line := scanner.Text()
					if strings.HasPrefix(line, "E:ID_PART_ENTRY_TYPE=") {
						parttype = strings.TrimPrefix(line, "E:ID_PART_ENTRY_TYPE=")
					}
					if strings.HasPrefix(line, "E:ID_FS_TYPE=") {
						fstype = strings.TrimPrefix(line, "E:ID_FS_TYPE=")
					}
					if strings.HasPrefix(line, "E:DEVNAME=") {
						devnameStr = strings.TrimPrefix(line, "E:DEVNAME=")
					}
					if strings.HasPrefix(line, "E:ID_PART_TABLE_TYPE=") {
						tableType = strings.TrimPrefix(line, "E:ID_PART_TABLE_TYPE=")
					}
				}
				if err := scanner.Err(); err != nil {
					diagnostics = append(diagnostics, BlockDeviceDiagnostic{Source: "/run/udev/data/" + file.Name(), Error: "scanner error: " + err.Error()})
				}
				_ = f.Close()

				path := ""
				if devnameStr != "" {
					path = devnameStr
				} else {
					target, err := osProv.Readlink(filepath.Join("/sys/dev/block", majmin))
					if err == nil && target != "" {
						path = "/dev/" + filepath.Base(target)
					} else {
						// Can't determine path, skip
						continue
					}
				}

				if strings.HasPrefix(path, "/dev/loop") || strings.HasPrefix(path, "/dev/ram") || strings.HasPrefix(path, "/dev/sr") {
					continue
				}

				dev := getOrCreate(majmin, path)
				available = true
				if parttype != "" {
					dev.PartType = parttype
				}
				if fstype != "" {
					dev.FSType = fstype
				}
				if a.IncludeTopology && scanner.Err() == nil && tableType != "" {
					dev.Layout = &BlockLayout{}
					switch tableType {
					case "gpt", "dos", "mbr":
						dev.Layout.TableType = tableType
					default:
						diagnostics = append(diagnostics, BlockDeviceDiagnostic{Source: "/run/udev/data/" + file.Name(), Error: "partition-table type metadata unrecognized; unknown"})
					}
				}
			}
		}
	} else {
		diagnostics = append(diagnostics, BlockDeviceDiagnostic{Source: "/run/udev/data", Error: err.Error()})
	}

	// Helpers for symlink resolution
	resolveAliasDir := func(dir string, setFunc func(dev *BlockDevice, name string)) {
		entries, err := osProv.ReadDir(dir)
		if err != nil {
			if !os.IsNotExist(err) {
				diagnostics = append(diagnostics, BlockDeviceDiagnostic{Source: dir, Error: err.Error()})
			}
			return
		}
		for _, entry := range entries {
			target, err := osProv.Readlink(filepath.Join(dir, entry.Name()))
			if err == nil {
				// Avoid filepath.Abs which touches real host fs. We know the symlink structure.
				absTarget := filepath.Clean(filepath.Join(dir, target))

				// Find device by path
				for _, dev := range devicesByID {
					if dev.Path == absTarget {
						setFunc(dev, entry.Name())
						break
					}
				}
			} else {
				diagnostics = append(diagnostics, BlockDeviceDiagnostic{Source: filepath.Join(dir, entry.Name()), Error: "readlink failed: " + err.Error()})
			}
		}
	}

	// 3. Discover UUIDs
	resolveAliasDir("/dev/disk/by-uuid", func(dev *BlockDevice, name string) { dev.UUID = name })

	// 4. Discover Labels
	resolveAliasDir("/dev/disk/by-label", func(dev *BlockDevice, name string) { dev.Label = name })

	// 5. Discover PARTUUID
	resolveAliasDir("/dev/disk/by-partuuid", func(dev *BlockDevice, name string) { dev.PartUUID = name })

	// Discover generic aliases
	for _, dir := range []string{"/dev/disk/by-partlabel", "/dev/disk/by-id", "/dev/disk/by-path"} {
		resolveAliasDir(dir, func(dev *BlockDevice, name string) { dev.Aliases = append(dev.Aliases, dir+"/"+name) })
	}

	// 6. Discover Mountpoints
	if mountsData, err := osProv.ReadFile("/proc/mounts"); err == nil {
		lines := strings.Split(string(mountsData), "\n")

		var deviceList []BlockDevice
		for _, dev := range devicesByID {
			deviceList = append(deviceList, *dev)
		}
		invTemp := BlockDeviceInventory{Devices: deviceList}

		for _, line := range lines {
			fields := strings.Fields(line)
			if len(fields) >= 3 {
				devicePath := fields[0]
				mountPoint := fields[1]
				fsType := fields[2]

				if matched := invTemp.Resolve(devicePath); matched != nil {
					for _, dev := range devicesByID {
						if dev.Path == matched.Path || (dev.DeviceID != "" && matched.DeviceID != "" && dev.DeviceID == matched.DeviceID) {
							dev.MountPoints = append(dev.MountPoints, mountPoint)
							if dev.FSType == "" {
								dev.FSType = fsType
							}
							break
						}
					}
				}
			}
		}
	} else {
		diagnostics = append(diagnostics, BlockDeviceDiagnostic{Source: "/proc/mounts", Error: err.Error()})
	}

	var result []BlockDevice

	// Deduplicate by taking unique pointers
	uniqueDevs := make(map[*BlockDevice]bool)
	for _, dev := range devicesByID {
		if !uniqueDevs[dev] {
			uniqueDevs[dev] = true
			result = append(result, *dev)
		}
	}

	for i := range result {
		// Unique and sort mountpoints
		dev := &result[i]
		mpMap := make(map[string]bool)
		var mps []string
		for _, m := range dev.MountPoints {
			if !mpMap[m] {
				mpMap[m] = true
				mps = append(mps, m)
			}
		}
		sort.Strings(mps)
		dev.MountPoints = mps

		// Unique and sort aliases
		aliasMap := make(map[string]bool)
		var aliases []string
		for _, a := range dev.Aliases {
			if !aliasMap[a] {
				aliasMap[a] = true
				aliases = append(aliases, a)
			}
		}
		sort.Strings(aliases)
		dev.Aliases = aliases
	}

	// Deterministic ordering by path
	sort.Slice(result, func(i, j int) bool {
		if result[i].Path != result[j].Path {
			return result[i].Path < result[j].Path
		}
		return result[i].DeviceID < result[j].DeviceID
	})
	if a.IncludeTopology {
		for i := range result {
			diagnostics = append(diagnostics, enrichBlockLayout(osProv, &result[i])...)
		}
	}

	return BlockDeviceInventory{
		Devices:     result,
		Diagnostics: diagnostics,
		Available:   available,
	}, nil
}

func (a ActualFS) GetHostKernelVersion() string {
	b, err := a.getOS().ReadFile("/proc/version")
	if err == nil {
		return string(b)
	}
	b, err = a.getOS().ReadFile("/proc/sys/kernel/osrelease")
	if err == nil {
		return string(b)
	}
	return ""
}

type CacheFS struct {
	Cache         *Cache
	FS            fs.FS
	FileInfo      map[string]FileInfoResult
	OfflineReplay bool
}

func NewCacheFS(cache *Cache, mockFS fs.FS) *CacheFS {
	if mockFS == nil {
		panic("CacheFS must be initialized with a valid fs.FS")
	}
	return &CacheFS{
		Cache: cache,
		FS:    mockFS,
	}
}

// ValidationCache makes explicit fixture observations available to rules that
// share a per-validation context cache, without consulting the host.
func (c *CacheFS) ValidationCache() *Cache { return c.Cache }

func (c *CacheFS) GetHostKernelVersion() string {
	if c.Cache != nil {
		if v, ok := c.Cache.Get("proc_version"); ok {
			if b, ok := v.([]byte); ok {
				return string(b)
			} else if s, ok := v.(string); ok {
				return s
			}
		}
		if v, ok := c.Cache.Get("proc_osrelease"); ok {
			if b, ok := v.([]byte); ok {
				return string(b)
			} else if s, ok := v.(string); ok {
				return s
			}
		}
	}
	if c.OfflineReplay {
		return ""
	}
	return ActualFS{}.GetHostKernelVersion()
}

func (c *CacheFS) CheckFileExists(path string) FileExistsResult {
	if c.Cache != nil {
		if v, ok := c.Cache.Get(CacheKey("file_exists:" + path)); ok {
			if exists, ok := v.(bool); ok {
				if exists {
					return FileExists
				}
				return FileDoesNotExist
			}
			if result, ok := v.(FileExistsResult); ok {
				return result
			}
		}
	}
	if c.FS != nil {
		checkPath := path
		if checkPath != "" && checkPath[0] == '/' {
			checkPath = checkPath[1:]
		}
		_, err := fs.Stat(c.FS, checkPath)
		if err == nil {
			return FileExists
		}
		if c.OfflineReplay {
			if os.IsPermission(err) {
				return FilePermissionDenied
			}
			return Unknown
		}
		if os.IsPermission(err) {
			return FilePermissionDenied
		}
		if os.IsNotExist(err) {
			return FileDoesNotExist
		}
		return Unknown
	}
	panic("CacheFS must be initialized with a valid fs.FS")
}

func (c *CacheFS) GetFileInfo(path string) (FileInfoResult, error) {
	if c.FileInfo != nil {
		if info, ok := c.FileInfo[path]; ok {
			return info, nil
		}
	}
	if c.Cache != nil {
		if v, ok := c.Cache.Get(CacheKey("fstab_state")); ok {
			if s, ok := v.(string); ok && strings.ToLower(s) == "unknown" {
				return FileInfoResult{State: Unknown}, nil
			}
		}
		res := FileInfoResult{State: Exists}
		found := false
		if v, ok := c.Cache.Get(CacheKey("fstab_mode")); ok {
			var mode uint64
			var err error
			switch val := v.(type) {
			case string:
				mode, err = strconv.ParseUint(val, 8, 32)
			case int:
				mode = uint64(val)
			}
			if err == nil {
				res.Mode = fs.FileMode(mode)
				found = true
			}
		}
		if v, ok := c.Cache.Get(CacheKey("fstab_uid")); ok {
			switch val := v.(type) {
			case string:
				if u, err := strconv.Atoi(val); err == nil {
					res.UID = &u
					found = true
				}
			case int:
				res.UID = &val
				found = true
			}
		}
		if v, ok := c.Cache.Get(CacheKey("fstab_gid")); ok {
			switch val := v.(type) {
			case string:
				if g, err := strconv.Atoi(val); err == nil {
					res.GID = &g
					found = true
				}
			case int:
				res.GID = &val
				found = true
			}
		}
		if v, ok := c.Cache.Get(CacheKey("fstab_write_acl")); ok {
			switch val := v.(type) {
			case bool:
				res.HasWriteACL = &val
				found = true
			case string:
				b := strings.ToLower(val) == "true" || val == "1"
				res.HasWriteACL = &b
				found = true
			}
		}
		if found {
			return res, nil
		}
	}
	if c.OfflineReplay {
		return FileInfoResult{State: Unknown}, nil
	}
	if c.FS != nil {
		p := path
		if p != "" && p[0] == '/' {
			p = p[1:]
		}
		info, err := fs.Stat(c.FS, p)
		if err == nil {
			res := FileInfoResult{
				State: Exists,
				Mode:  info.Mode(),
			}
			extractOSFileInfo(info, &res)
			return res, nil
		}
		if os.IsNotExist(err) {
			return FileInfoResult{State: DoesNotExist}, nil
		}
		if os.IsPermission(err) {
			return FileInfoResult{State: PermissionDenied}, nil
		}
	}
	return FileInfoResult{State: Unknown}, nil
}

func (c *CacheFS) CheckUserExists(uid int) ExistState {
	if c.Cache != nil {
		cacheKey := CacheKey("user_exists:" + strconv.Itoa(uid))
		if v, ok := c.Cache.Get(cacheKey); ok {
			if exists, ok := v.(bool); ok {
				if exists {
					return Exists
				}
				return DoesNotExist
			}
			if result, ok := v.(ExistState); ok {
				return result
			}
		}
	}
	if c.FS == nil {
		return Unknown
	}
	result := observeAccountFile(c.FS.Open, "etc/passwd", uid, true)
	if c.Cache != nil {
		c.Cache.Set(CacheKey("user_exists:"+strconv.Itoa(uid)), result)
	}
	return result
}

func (c *CacheFS) CheckGroupExists(gid int) ExistState {
	if c.Cache != nil {
		cacheKey := CacheKey("group_exists:" + strconv.Itoa(gid))
		if v, ok := c.Cache.Get(cacheKey); ok {
			if exists, ok := v.(bool); ok {
				if exists {
					return Exists
				}
				return DoesNotExist
			}
			if result, ok := v.(ExistState); ok {
				return result
			}
		}
	}
	if c.FS == nil {
		return Unknown
	}
	result := observeAccountFile(c.FS.Open, "etc/group", gid, false)
	if c.Cache != nil {
		c.Cache.Set(CacheKey("group_exists:"+strconv.Itoa(gid)), result)
	}
	return result
}

func (c *CacheFS) GetBlockDevices() (BlockDeviceInventory, error) {
	if c.Cache != nil {
		if v, ok := c.Cache.Get("block_devices_error"); ok {
			return BlockDeviceInventory{Available: false}, fmt.Errorf("%v", v)
		}
		if v, ok := c.Cache.Get(CacheKey("block_devices")); ok {
			if devs, ok := v.([]BlockDevice); ok {
				return BlockDeviceInventory{Devices: devs, Available: true}, nil
			}
			if inv, ok := v.(BlockDeviceInventory); ok {
				return inv, nil
			}
		}
	}
	return BlockDeviceInventory{Available: false}, nil
}

func (c *CacheFS) CheckBlockDeviceExists(dev string) ExistState {
	if !c.OfflineReplay && (strings.HasPrefix(dev, "/dev/ubd") || strings.HasPrefix(dev, "mtd:")) {
		return Exists
	}
	resolvedPath := c.ResolveDevicePath(dev)

	if c.Cache != nil {
		// The exact query is authoritative, including an explicit unknown result.
		if v, ok := c.Cache.Get(CacheKey("block_device_exists:" + dev)); ok {
			if result, ok := v.(ExistState); ok {
				return result
			}
		}

		if v, ok := c.Cache.Get(CacheKey("block_device_exists:" + resolvedPath)); ok {
			if result, ok := v.(ExistState); ok {
				return result
			}
		}

		// File and block-device observations are independent in snapshots.
		if c.OfflineReplay {
			return Unknown
		}

		if v, ok := c.Cache.Get(CacheKey("file_exists:" + resolvedPath)); ok {
			if exists, ok := v.(bool); ok {
				if exists {
					return Exists
				}
				return DoesNotExist
			}
			if result, ok := v.(ExistState); ok {
				return result
			}
		}

		// Fallback check the original requested path on file_exists
		if v, ok := c.Cache.Get(CacheKey("file_exists:" + dev)); ok {
			if exists, ok := v.(bool); ok {
				if exists {
					return Exists
				}
				return DoesNotExist
			}
			if result, ok := v.(ExistState); ok {
				return result
			}
		}
	}
	if c.OfflineReplay {
		return Unknown
	}
	if c.FS != nil {
		checkPath := resolvedPath
		if checkPath != "" && checkPath[0] == '/' {
			checkPath = checkPath[1:]
		}
		_, err := fs.Stat(c.FS, checkPath)
		if err == nil {
			return Exists
		}
		if os.IsPermission(err) {
			return PermissionDenied
		}
		if os.IsNotExist(err) {
			return DoesNotExist
		}
		return Unknown
	}
	panic("CacheFS must be initialized with a valid fs.FS")
}

func (c *CacheFS) ResolveDevicePath(dev string) string {
	if c.Cache != nil {
		if v, ok := c.Cache.Get(CacheKey("resolved_device:" + dev)); ok {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	return ResolveDevicePath(dev)
}

func findDeviceByPathOrAttr(devs []BlockDevice, dev string) *BlockDevice {
	if dev == "" {
		return nil
	}

	if strings.HasPrefix(dev, "UUID=") {
		uuid := strings.Trim(strings.TrimPrefix(dev, "UUID="), `"'`)
		for i := range devs {
			if strings.EqualFold(devs[i].UUID, uuid) {
				return &devs[i]
			}
		}
	}
	if strings.HasPrefix(dev, "LABEL=") {
		label := normalizeDiskReference(strings.Trim(strings.TrimPrefix(dev, "LABEL="), `"'`))
		for i := range devs {
			if normalizeDiskReference(devs[i].Label) == label {
				return &devs[i]
			}
		}
	}
	if strings.HasPrefix(dev, "PARTUUID=") {
		partuuid := strings.Trim(strings.TrimPrefix(dev, "PARTUUID="), `"'`)
		for i := range devs {
			if strings.EqualFold(devs[i].PartUUID, partuuid) {
				return &devs[i]
			}
		}
	}
	if strings.HasPrefix(dev, "PARTLABEL=") {
		partlabel := normalizeDiskReference(strings.Trim(strings.TrimPrefix(dev, "PARTLABEL="), `"'`))
		for i := range devs {
			for _, alias := range devs[i].Aliases {
				if strings.HasPrefix(alias, "/dev/disk/by-partlabel/") && normalizeDiskReference(strings.TrimPrefix(alias, "/dev/disk/by-partlabel/")) == partlabel {
					return &devs[i]
				}
			}
		}
	}
	if strings.HasPrefix(dev, "ID=") {
		id := strings.Trim(strings.TrimPrefix(dev, "ID="), `"'`)
		expectedAlias := "/dev/disk/by-id/" + id
		for i := range devs {
			for _, alias := range devs[i].Aliases {
				if alias == expectedAlias {
					return &devs[i]
				}
			}
		}
	}

	if strings.HasPrefix(dev, "/dev/disk/by-uuid/") {
		uuid := strings.TrimPrefix(dev, "/dev/disk/by-uuid/")
		for i := range devs {
			if strings.EqualFold(devs[i].UUID, uuid) {
				return &devs[i]
			}
		}
	}
	if strings.HasPrefix(dev, "/dev/disk/by-label/") {
		label := normalizeDiskReference(strings.TrimPrefix(dev, "/dev/disk/by-label/"))
		for i := range devs {
			if normalizeDiskReference(devs[i].Label) == label {
				return &devs[i]
			}
		}
	}
	if strings.HasPrefix(dev, "/dev/disk/by-partuuid/") {
		partuuid := strings.TrimPrefix(dev, "/dev/disk/by-partuuid/")
		for i := range devs {
			if strings.EqualFold(devs[i].PartUUID, partuuid) {
				return &devs[i]
			}
		}
	}
	if strings.HasPrefix(dev, "/dev/disk/by-partlabel/") {
		partlabel := normalizeDiskReference(strings.TrimPrefix(dev, "/dev/disk/by-partlabel/"))
		for i := range devs {
			for _, alias := range devs[i].Aliases {
				if strings.HasPrefix(alias, "/dev/disk/by-partlabel/") && normalizeDiskReference(strings.TrimPrefix(alias, "/dev/disk/by-partlabel/")) == partlabel {
					return &devs[i]
				}
			}
		}
	}

	for i := range devs {
		for _, alias := range devs[i].Aliases {
			if alias == dev {
				return &devs[i]
			}
		}
	}

	for i := range devs {
		if devs[i].Path == dev {
			return &devs[i]
		}
	}

	return nil
}

func normalizeDiskReference(value string) string {
	var b strings.Builder
	for i := 0; i < len(value); {
		if value[i] == '\\' && i+3 < len(value) {
			if value[i+1] == 'x' {
				if decoded, err := strconv.ParseUint(value[i+2:i+4], 16, 8); err == nil {
					b.WriteByte(byte(decoded))
					i += 4
					continue
				}
			} else if value[i+1] >= '0' && value[i+1] <= '7' && value[i+2] >= '0' && value[i+2] <= '7' && value[i+3] >= '0' && value[i+3] <= '7' {
				decoded, _ := strconv.ParseUint(value[i+1:i+4], 8, 8)
				b.WriteByte(byte(decoded))
				i += 4
				continue
			}
		}
		b.WriteByte(value[i])
		i++
	}
	return b.String()
}
