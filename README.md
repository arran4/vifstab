# vifstab

Linux fstab verification, with an experimental visudo-inspired editing workflow.

**Pre-release:** start with read-only verification or disposable fixture files.
Do not rely on the current RCS history to recover an original system file.

## Getting started

Build with Go 1.25 or a compatible newer toolchain:

```sh
go build -o vifstab ./cmd/vifstab
./vifstab
./vifstab verify --file ./example.fstab
./vifstab verify --static --file ./example.fstab
```

Bare invocation verifies `/etc/fstab` without changing it. No elevation is
performed automatically. Live observations reflect the current host; static
verification does not query host devices, accounts or supported filesystems.

Try an isolated example without root privileges or touching your system fstab:

```sh
printf 'tmpfs /mnt/demo tmpfs size=64M 0 0\n' > example.fstab
./vifstab verify --static --file example.fstab
./vifstab format --file example.fstab
```

The first command checks the configuration; the second prints aligned text.
Neither changes the input file. For installation and binary downloads, see
[Installation](docs/INSTALLATION.md).

## What you can do

| Command | Purpose |
| --- | --- |
| `verify` | Validate configuration and report findings without writing |
| `verify --capture case.txtar` | Save a private support snapshot; review it before sharing |
| `verify --snapshot case.txtar` | Reproduce recorded observations offline |
| `format` | Print aligned text; `--in-place` explicitly enables writing |
| `edit` | Open a temporary copy in your editor, validate and save |
| `diagram DEVICE` | Display partition information |
| `uefi DEVICE MOUNTPOINT` | Experimental firmware correlation |
| `manpage`, `version`, `help` | Reference and version information |

Warnings, security findings and errors block verification (exit 1); information
is nonblocking. Unknown observations do not establish absence or safety.
Validation cannot guarantee bootability or runtime mount behaviour.

## Documentation

[Online user guide](https://arran4.github.io/vifstab/) .

- [Usage and safety](docs/USER-GUIDE.md)
- [Save behaviour](docs/SAVE-SAFETY.md)
- [Capture privacy](docs/CAPTURE-PRIVACY.md)
- [Mount options](docs/MOUNT-OPTIONS.md), [extensions](docs/EXTENSION-OPTIONS.md)
  and [systemd options](docs/SYSTEMD-OPTIONS.md)
- [Account observations](docs/ACCOUNT-OBSERVATIONS.md)
- [Text inputs](docs/TEXT-INPUTS.md)
- [Partition diagrams](docs/DIAGRAM-SOURCES.md)
- [Manual](cmd/vifstab/manpage.md)

Linux is the immediate target. BSD and other fstab dialects are future work.
For bugs, examples of missing validation or suggestions, use
[GitHub issues](https://github.com/arran4/vifstab/issues). Review/redact support
captures before uploading them.

[BSD 3-Clause license](LICENSE).
