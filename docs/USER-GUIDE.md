---
title: Usage and safety
---
# Getting started

```sh
vifstab verify --file ./fstab
vifstab verify --static --file ./fstab
vifstab format --file ./fstab
vifstab verify --file - --static < ./fstab
```

Verification is read-only, including when invoked without a command or as root.
Named live verification uses metadata from the current machine, not the machine
where an alternate fstab will eventually be installed. Static verification
checks host-independent rules; unavailable observations remain unknown.

## Editing (experimental)

Use disposable copies for testing. Keep independent backups before using the
editor on system files: earlier RCS revisions are not reliably recoverable yet.

```sh
vifstab edit --file ./fstab --backup-dir ./backups
vifstab format --file ./fstab --in-place --backup-dir ./backups
```

The editor uses VISUAL, then EDITOR, then vi, and inherits caller privileges.
It edits a temporary copy. Blocking findings let you re-edit, explicitly
override or abort. In-place formatting is explicit and never automatically
reloads systemd. For edit, systemd reload is opt-in; a reload failure does not
undo a saved file.

The current archive default is the caller's cache directory; different files
with the same basename need separate backup locations. Current metadata policy
defaults to strict; supported and best-effort are selectable, but the policy
is under review. See [save safety](SAVE-SAFETY.md).

## Reporting problems

```sh
vifstab verify --file ./fstab --capture case.txtar
vifstab verify --snapshot case.txtar
```

Captures are redacted by default, but redaction is not anonymity. Manually review
the entire snapshot before sharing; keep unredacted captures private.
See [capture privacy](CAPTURE-PRIVACY.md). Report the version, command, expected
and actual behavior, and a reviewed reproducible example to
[GitHub issues](https://github.com/arran4/vifstab/issues).

## Limitations and roadmap

Linux is the immediate platform; other dialects and BSD are future work.
Verification is best-effort and cannot prove bootability, complete filesystem
support or current mount state. Experimental UEFI and diagram reports are not
a complete boot or storage topology audit.

Planned before recommending real-system editing: recoverable conventional RCS
history (including original contents), consistent optimistic drift detection,
best-effort metadata preservation and clearer system-file permission warnings.
These are roadmap items, not claims about the current implementation.
