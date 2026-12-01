---
title: "Mount-option validation"
---
Verification preserves option order, repeated options, quoted commas and escapes.
A bare flag and an explicitly empty value are different. Formatting does not
rewrite option values. Repeated values may be meaningful for a mount helper;
a last-value interpretation is not a guarantee of actual runtime behaviour.

Known syntax and option combinations are checked where implemented. Unknown
ordinary options can be errors; unknown userspace extensions are reported as
unverified information. See [extension options](EXTENSION-OPTIONS.md) and
[systemd options](SYSTEMD-OPTIONS.md).

Validation is not an emulation of all mount helpers or kernel versions. It
cannot prove that the target filesystem supports an option or that a mount
will succeed. Review warnings and the target platform's documentation.
