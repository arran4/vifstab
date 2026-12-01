---
title: Account observations
---
Numeric user and group IDs are checked against the syntax and range supported
by the filesystem. A valid ID is not necessarily known to exist on this machine.

A matching local passwd or group record establishes presence. Missing,
unreadable or unmatched local records do not prove absence: NSS can obtain
accounts from other sources. Explicit recorded observations may establish
absence. Verification does not query directory servers or enumerate accounts.

See [passwd(5)](https://man7.org/linux/man-pages/man5/passwd.5.html),
[group(5)](https://man7.org/linux/man-pages/man5/group.5.html) and
[nsswitch.conf(5)](https://man7.org/linux/man-pages/man5/nsswitch.conf.5.html).
