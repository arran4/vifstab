---
title: vifstab — Linux fstab verification
---
Check a filesystem configuration before relying on it. vifstab is a Linux
system utility for read-only verification, formatting and experimental,
visudo-inspired editing.

**Experimental:** help test verification with disposable files. Do not rely
on current RCS history as the only backup of a real system fstab.

## Try it without root

[Install or build vifstab](INSTALLATION.md), then:

```sh
printf 'tmpfs /mnt/demo tmpfs size=64M 0 0\n' > example.fstab
vifstab verify --static --file example.fstab
vifstab format --file example.fstab
```

No mount, unmount, privilege elevation or file replacement is performed by
these commands. Live verification adds observations from the current host;
static verification leaves unavailable facts unknown.

## Explore

- [Usage and safety](USER-GUIDE.md) — command examples, editing and reporting problems.
- [Mount option validation](MOUNT-OPTIONS.md) — what is checked and what is not.
- [Save limitations](SAVE-SAFETY.md) — replacement, drift and history.
- [Capture privacy](CAPTURE-PRIVACY.md) — review the entire capture before sharing.

Feedback, reproducible cases and patches are welcome via
[GitHub issues](https://github.com/arran4/vifstab/issues).
See [other projects](https://arran4.github.io/) for related tools.
