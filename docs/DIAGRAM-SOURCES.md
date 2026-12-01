---
title: "Diagram sources and limits"
---
`vifstab diagram DEVICE_OR_IMAGE` is read-only. It keeps the caller's credentials
and uses no discovery commands, mount operations or privilege acquisition.

## Block-device references

Block-device arguments use available Linux kernel/udev metadata, including recognized UUID/alias references, partition ranges, parent links and observed partition-table labels. They do not open the block device for data I/O or parse its contents.

The metadata view describes observed kernel ranges and udev labels. It does not
prove that an on-disk table is complete, current or valid. Metadata can be partial,
stale or unavailable; unusable topology fields stay unknown and diagnostics are
retained. A missing correlation is not proof that a device or partition is absent.
The existing inventory filters remain; unsupported or uncorrelated objects may
therefore have only an unknown diagram. No raw-read fallback is used.

`?` means unverified space, **not free space**. `*` means multiple observations
fall into the same approximate character cell. Missing/zero/inconsistent sizes
are not used for division or invented ranges. Filesystem-type labels are metadata
observations, not filesystem-content verification. Mountpoint information, where
available through the normal inventory, remains optional.

The Linux block layer expresses these size/start fields in 512-byte sectors,
independent of logical/physical block size. References:
[partition attributes](https://github.com/torvalds/linux/blob/f66469d9905b39d2c260a15d7d6db450f4db67c1/block/partitions/core.c),
[size attribute](https://github.com/torvalds/linux/blob/f66469d9905b39d2c260a15d7d6db450f4db67c1/block/genhd.c),
and [sector units](https://github.com/torvalds/linux/blob/f66469d9905b39d2c260a15d7d6db450f4db67c1/include/linux/blk_types.h).

Diagram topology is not included in support snapshots; diagram replay is not supported.

## Regular disk images

Regular image files retain GPT/MBR partition-table parsing and the existing ASCII
format. Image parsing reads the supplied regular file; it is separate from
block-device metadata rendering. Symlinked regular images remain supported.

On Linux, an `O_PATH` metadata reference is checked before any data descriptor is
opened. A read-only descriptor is then obtained through that stable object under
`/proc/self/fd`, checked again for regular type/identity, and supplied to the
existing parser as a read-only backend without a pathname to reopen. Replacing
the original path with a device or FIFO cannot redirect that read. Both handles
use close-on-exec. A failed check/refused read remains an error; there is no
unsafe path-based fallback. See [open(2)](https://man7.org/linux/man-pages/man2/open.2.html).

This safe image opener currently requires Linux metadata/proc-fd interfaces;
unavailable interfaces or other platforms report the limitation. Linux is the
current platform target. Compatibility is not guaranteed for every kernel.

Image parsing is not a filesystem-content validator or a guarantee against
concurrent changes to an image. Invalid/truncated tables, nonregular objects and
out-of-file partition bounds are refused. No live filesystem is mounted.

## Btrfs contents

The Btrfs subvolume option no longer consults the host VFS to infer contents of a
block filesystem. Unobserved contents stay unchecked/unknown. Explicit offline
fixture observations remain supported; an unrelated existing or missing host path
cannot establish whether that subvolume exists on the device.


Review device paths and layout details before sharing diagram output publicly.
