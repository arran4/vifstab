---
title: "Save behaviour and limitations"
---
Editing is experimental. Keep an independent backup and use disposable copies
for testing. RCS currently cannot reliably recover earlier revisions; do not
rely on it as your only backup.

The editor runs with your credentials on a temporary copy, then checks the
configuration. Saving replaces the resolved regular-file target with a
same-directory temporary file; existing symbolic links are retained.
Broken links, loops and nonregular targets are rejected. The editor checks
source identity and contents for changes before replacement. A detected
conflict refuses the save and attempts to retain the edited copy. These checks
are optimistic, not a lock or guarantee against concurrent writers. In-place
formatting does not yet have equivalent source drift detection.

Current saves attempt to preserve ownership, permission bits, ACLs and
extended attributes. The current default is strict; supported and best-effort
are available with --metadata-policy. Platform and filesystem support differ,
and this is not a guarantee that all metadata is preserved. The policy is
under review: best-effort preservation and clear documentation are planned.
Verification reports observed unsafe permissions; it does not repair them.

After replacement, a directory-sync, RCS or reload failure may mean the new
file is already installed. Read the error and inspect the destination before
retrying. If a private recovery file is reported, reconcile it with the live
file and remove the copy when no longer needed. Recovery creation may fail;
do not assume a recovery copy exists without checking its reported path.

Current history uses a caller cache directory and basename-based archive names.
For alternate files, specify separate backup directories to avoid collisions.
Conventional persistent RCS placement and recovery of the original bytes before
replacement are planned, not available guarantees today.
