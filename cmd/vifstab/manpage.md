# vifstab(1)

## NAME

vifstab - verify, format, and safely edit Linux fstab files

## SYNOPSIS

**vifstab**

**vifstab verify** \[**--file** *PATH*\|**-**\] \[**--static**\] \[**--capture** *FILE*\|**-**\] \[**--unredacted**\]

**vifstab verify --snapshot** *FILE*\|**-**

**vifstab edit** \[**--file** *PATH*\] \[**--backup-dir** *DIR*\] \[**--metadata-policy** *MODE*\] \[**--systemd-reload** **auto**\|**warn**\|**never**\]

**vifstab format** \[**--file** *PATH*\|**-**\] \[**--in-place**\|**-i**\] \[**--backup-dir** *DIR*\] \[**--metadata-policy** *MODE*\]

**vifstab diagram** *DEVICE*

**vifstab uefi** *DEVICE* *MOUNTPOINT*

**vifstab manpage** \[**--output** *FILE*\]

**vifstab version**

**vifstab help** \[*COMMAND*\]

## DESCRIPTION

**vifstab** verifies Linux **fstab**(5) files read-only by default, prints aligned
fstab text, and provides an explicit **visudo**-inspired editor workflow. Bare
invocation runs **verify** on */etc/fstab* without changing any file, opening an
editor, mounting filesystems, or elevating privileges.

Unavailable host metadata (permissions, unmounted filesystems, missing EFI
variables, or unreadable sysfs/udev nodes) is reported as *unknown* rather than
definite absence. Linux is the primary target; validation cannot guarantee
bootability or runtime mount success.

Editing and in-place formatting are currently experimental: keep an independent
backup before modifying a real system configuration.

## COMMANDS

**verify**
: Validate an fstab file without modifying it. With **--static**, skip live host
  queries so environment observations remain unknown. With **--capture** *FILE*,
  write a redacted support archive (**0600**, exclusive creation, or stdout via
  **-**); always inspect captures manually before sharing. **--unredacted**
  retains raw identifiers during capture. With **--snapshot** *FILE*, replay a
  saved archive offline without host fallback.

**edit**
: Copy the target file to a temporary file, invoke **VISUAL**/**EDITOR**/**vi**
  directly (without a shell), validate the result, and prompt on blocking
  findings (**e**dit again, **c**ontinue, **q**uit). Saves atomically into the
  resolved target directory with optimistic drift detection. **--systemd-reload**
  controls post-save **systemctl daemon-reload** handling (**warn**, **auto**,
  or **never**).

**format**
: Align columns and print formatted fstab output. Writing requires explicit
  **--in-place** (**-i**) on a named file (not stdin) and uses the safe save
  path without reloading systemd.

**diagram** *DEVICE*
: Print kernel/udev metadata for a block device without reading device contents,
  or inspect GPT/MBR partitions on a regular disk image file read-only.

**uefi** *DEVICE* *MOUNTPOINT*
: Perform experimental native EFI variable correlation against canonical block
  inventory.

**manpage** \[**--output** *FILE*\]
: Write this manual page (default *vifstab.1*).

**version**, **help**
: Print build metadata or command usage.

## EXIT STATUS

**0**
: Completed successfully, or aborted cleanly from the edit prompt.

**1**
: Blocking findings (**warning**, **security**, **error**), invalid arguments,
  or operational failure. **info** diagnostics are non-blocking.

## ENVIRONMENT

**VISUAL**, **EDITOR**
: Editor command and flags (checked in order, default **vi**); `--` and the
  temporary file path are appended directly without a shell. **SUDO_EDITOR** is
  ignored.

**XDG_CACHE_HOME**, **HOME**
: Locate default user cache directory (`$XDG_CACHE_HOME/vifstab` or
  `$HOME/.cache/vifstab`) when **--backup-dir** is omitted.

## FILES

*/etc/fstab*
: Default target for bare invocation and subcommands without **--file**.

*vifstab.1*
: Default destination for **vifstab manpage**.

## SAFETY AND LIMITATIONS

**vifstab** inherits caller credentials cleanly and never acquires privileges or
runs external discovery commands (**lsblk**, **blkid**, **udevadm**, **fdisk**,
**efibootmgr**, **bootctl**, **findmnt**). Target inspection follows symlinks via
stat/metadata interfaces and warns on unsafe target ownership, mode bits, or
POSIX write ACLs without altering permissions automatically.

See the detailed user documentation in `docs/` (`USER-GUIDE.md`,
`SAVE-SAFETY.md`, `CAPTURE-PRIVACY.md`, `MOUNT-OPTIONS.md`) or at
<https://arran4.github.io/vifstab/>.

## SEE ALSO

**fstab**(5), **mount**(8), **systemctl**(1), **visudo**(8)
