---
title: "Offline systemd generator-option checks"
---
Known `x-systemd.*` options are checked offline across filesystem types, including swap and bind. Options retain their order and spelling.

These checks need no daemon, systemd installation, mountpoint, mounted filesystem
or block-device access. They do not run `systemctl` or alter process credentials.
Optional post-save daemon reload remains a separate explicit editing operation;
a reload is not a remount.

## What is checked

| Family | Offline check |
| --- | --- |
| automount, makefs, growfs, rw-only, pcrfs, validatefs | Bare flags; reject `=value` and `=` |
| idle-timeout, device-timeout, mount-timeout | Nonempty nonnegative systemd time span |
| requires, wants, before, after, wanted-by, required-by, onfailure | Nonempty unit/path dependency; repetitions retained |
| requires-mounts-for, wants-mounts-for | Nonempty absolute path; repetitions retained |
| device-bound | Bare option or supported case-insensitive boolean |
| graceful-option | Nonempty kernel-option shape; repeatable; exclude known userspace controls |

Time spans include decimal seconds, fractions, compound units such as `1h30min`,
standard microsecond spellings, `infinity`, and standard fstab space escapes such
as `1h\04030min`. Arithmetic checks the unsigned microsecond domain rather than
Go's smaller `time.Duration` domain. Zero is accepted; the inspected generator
maps zero timeouts to infinity. Negative and overflowing spans are errors.
Quoted or remaining escaped duration forms are explicitly **unverified** rather
than claimed equivalent to the documented unquoted syntax. Source spelling stays
unchanged.

Dependency checks accept documented unit names and absolute device/mount paths.
Upstream also mangles shorthand or other strings. Such spellings receive
nonblocking unverified guidance instead of an invented universal rejection.
There is no unit-existence, path-existence, remote-host, kernel-support or
filesystem-content check. Accepting `graceful-option` syntax does not establish
that its nested option is supported by the target kernel or filesystem.

## Diagnostic policy

Malformed known syntax is an error with line, key, reason and correction.
Unknown/newer names stay nonblocking information and explicitly unverified;
`X-systemd.*` stays a distinct generic `X-` namespace.

Repeated dependency/path/graceful options keep all values. Repeated singleton
settings receive one informational review note; legitimate overriding syntax is
not turned into a new error, and each earlier value is still checked. Existing
native filesystem conflict policies are unchanged.

`auto` and `noauto` do not disable a requested ordinary automount. An idle timeout
without automount gets nonblocking guidance. Legacy `comment=systemd.automount`
is recognised for that context. Mandatory root/usr handling and swap limitations
are reported conservatively; ordinary on-demand semantics are not promised for
those entries. `makefs` calls attention to device initialization, without
examining whether a device is empty or performing an operation. `_netdev`,
`nofail` and initrd behavior are not inferred from syntax or live mount state.

## Versions and limits

Normal CLI verification has **no automatic systemd-version detector**. An absent,
malformed or unavailable observation produces nonblocking unknown information
once per entry containing known systemd options. A distro version, PID1 name or
executable filename is not used as a substitute. This does not claim systemd is
installed, absent or the active init system.

A recorded explicit target version may inform version-specific warnings. Ordinary CLI verification does not detect the installed systemd version and cannot establish support for a specific generator version.

The catalogue was checked against the upstream
[systemd.mount source at ec106549](https://github.com/systemd/systemd/blob/ec1065495802b32b42728914c29cc7252a9910fb/man/systemd.mount.xml),
[generator](https://github.com/systemd/systemd/blob/ec1065495802b32b42728914c29cc7252a9910fb/src/fstab-generator/fstab-generator.c),
and time/unit parsing sources. Newer catalogue entries include wants (257),
graceful-option and validatefs (258), and onfailure (262). Historical manuals show
wants-mounts-for absent in
[v255](https://github.com/systemd/systemd/blob/v255/man/systemd.mount.xml) and present
in [v256](https://github.com/systemd/systemd/blob/v256/man/systemd.mount.xml); the
current manual's combined v220 note is not applied to both path-option names.
This is a versioned, deliberately bounded catalogue, not complete emulation of a
particular generator, installed helpers, optional build features or initrd context.


