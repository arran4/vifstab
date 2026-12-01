---
title: "Configuration text inputs"
---
Fstab text inputs for verification, formatting and editing, and RCS archive text
reads, are classified before opening a data descriptor. Block-device inputs are
refused; unknown or inaccessible classification is an operational error. This
does not add device discovery or inspect any block-device contents.

Linux uses an `O_PATH` metadata reference, checks its type, and obtains read access
through that same inode under `/proc/self/fd`. A subsequent identity/type check
must also succeed. Retargeting the original pathname cannot redirect the data
open. Metadata and data descriptors use close-on-exec; the data descriptor is
read-only and ordinary permissions use the caller's credentials. There is no
unsafe pathname fallback when these interfaces are unavailable. See
[open(2)](https://man7.org/linux/man-pages/man2/open.2.html).

Regular files and symlinked files remain supported. Intentional named-pipe and
character-stream inputs retain blocking stream semantics. Formatting still
accepts piped stdin; its borrowed descriptor is checked before reading. A
caller-supplied block descriptor is refused as input. Standard input is not closed by the reader.

The pathname helper currently requires Linux. Other platforms or unavailable
metadata/proc-fd interfaces report an explicit limitation. Linux remains the
supported product target. This does not implement BSD support or infer privileges
from the process identity.

Safe opening does not guarantee that contents remain unchanged while being read. Do not use untrusted or concurrently modified paths for privileged edits.
