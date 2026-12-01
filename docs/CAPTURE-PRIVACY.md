---
title: "Privacy review for support cases"
---
Treat an fstab, a TXTAR archive and command output as potentially private. Nothing
is uploaded automatically by vifstab. You decide what to share and where. A
public issue or PR can expose its text and attachments, including earlier edits.

Use `vifstab verify --capture case.txtar` to create a support archive and `vifstab verify --snapshot case.txtar` to reproduce recorded observations offline. Captures do not yet preserve all file metadata.

Before sharing a case:

1. Work on a local copy. Inspect every archive section and all referenced text,
   including the fstab, observations, diagnostics and command output. Never
   attach an unreviewed original as an extra file or paste it into a log.
2. Remove credentials, passwords, tokens, mount `secret=`/`password=` values,
   credential files, key material and anything belonging to someone else.
3. Review UUID/PARTUUID/serial/WWN values, device aliases, labels, host/user/group
   names, network shares, IPs/domains, home paths, mount locations and firmware
   paths. Even ordinary identifiers can correlate a machine or person.
4. Replace identifying values consistently across the fstab, symlinks and all
   observations. Keep relationships needed to reproduce the bug; use invented
   values and document deliberate simplifications. Redaction can change semantics.
5. Remove unrelated sections and reduce to the smallest reproducible case. Run
   the offline replay command and compare the
   result. Missing observations should remain unknown, not become false negatives.
6. Review the final bytes again before submitting. Redaction is not anonymity,
   and a successful scanner does not prove that a capture is safe to publish.

## Recommended Synthetic Identifiers

When authoring test fixtures or sanitizing support cases manually, prefer clearly synthetic documentation/placeholder values and preserve cross-references:

| Category | Synthetic Example | Notes |
| --- | --- | --- |
| IPv4 addresses | `192.0.2.x`, `198.51.100.x`, `203.0.113.x` | RFC 5737 documentation ranges (avoid RFC 1918 `10.x` / `192.168.x`) |
| Domains / hosts | `server.example.test`, `nas.example.invalid` | RFC 2606 reserved test domains |
| UUIDs / FAT serials | `11111111-1111-1111-1111-111111111111`, `1111-2222` | Sequential/repeated test patterns |
| WWN / serials | `wwn-0x5000000000000001` | Placeholder hex identifiers |
| Users / paths | `example` / `user1`, `/home/example`, `/srv/example` | Avoid real usernames or local mount paths |
| Secrets / keys | `EXAMPLE_KEY_PLACEHOLDER==` (and remove real keys) | Use non-functional format-compatible placeholders |

Prefer synthetic fixtures over real captures where possible. If faithful
reproduction requires confidential data, stop and arrange a private channel
through [SECURITY.md](https://github.com/arran4/vifstab/blob/main/SECURITY.md). Do not publish the data to ask whether it
is sensitive. If you accidentally shared a secret, notify its owner privately,
rotate/revoke it where appropriate, and coordinate history/log remediation.

Do not mount, unmount, read raw block-device contents, run discovery commands or
escalate privileges to manufacture a support case. A device being unmounted or
unreadable means its contents are unknown. Review failure/unavailable states as
carefully as successful observations.
