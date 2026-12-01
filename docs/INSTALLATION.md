---
title: Installation
description: Build or install vifstab on Linux and try it with an ordinary file.
---
## Download a release

Check [GitHub Releases](https://github.com/arran4/vifstab/releases) for available
builds. Choose an archive for your Linux architecture (amd64 or arm64 if
published), review its release notes and verify any supplied checksums before
extracting. If no suitable release is available, build from source.

## Build from source

Install Git and Go 1.25 or a compatible newer toolchain, then:

```sh
git clone https://github.com/arran4/vifstab.git
cd vifstab
go build -o vifstab ./cmd/vifstab
./vifstab version
```

You do not need to regenerate the command code to build a normal checkout.

For personal use, install the executable in a directory on your PATH:

```sh
mkdir -p "$HOME/.local/bin"
install -m 0755 vifstab "$HOME/.local/bin/vifstab"
```

For system-wide installation, an administrator can instead use
`sudo install -m 0755 vifstab /usr/local/bin/vifstab`. Do not set the setuid bit.
Run verification as your ordinary user where possible; vifstab does not
automatically elevate privileges.

## First check

```sh
printf 'tmpfs /mnt/demo tmpfs size=64M 0 0\n' > example.fstab
vifstab verify --static --file example.fstab
vifstab format --file example.fstab
```

Neither command writes the example or changes mount state. For live checking,
omit `--static`; observations depend on the current host and your permissions.

Editing is experimental; see [save safety](SAVE-SAFETY.md) before trying it.
A native Linux installation is the intended way to use the tool. Container
images, if available, are isolated demonstration/test environments, not a
replacement for installing a system utility on the host.
