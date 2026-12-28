---
title: "Save behaviour and limitations"
---
Editing is experimental. Keep an independent backup and use disposable copies
for testing. RCS currently cannot reliably recover earlier revisions; do not
rely on it as your only backup.

The editor runs with your credentials on a temporary copy, then checks the
configuration. Saving replaces the resolved regular-file target with a
same-directory temporary file; existing symbolic links are retained.
Broken links, loops and nonregular targets are rejected. Both interactive edits
and `format --in-place` snapshot source identity, basic mode/ownership and
content before replacement. A detected conflict refuses the save; `format
--in-place` leaves the source untouched without a recovery copy, while
interactive edits let you print your changes, view a diff, retain a private
recovery copy or quit. These checks are optimistic, not a lock or guarantee
against concurrent writers.

By default (`--metadata-policy=best-effort`), saves preserve file mode, special
bits and existing ownership where practical without unnecessary `chown` calls,
and copy supported POSIX ACLs and safe extended attributes while avoiding
content-bound integrity attributes (such as IMA/EVM digests or capabilities)
and keeping inherited security labels intact. Pass `--metadata-policy=none` to
skip metadata preservation. Platform and filesystem capabilities differ;
unsupported features are not guaranteed, and detected preservation failures or
observed insecure permissions are reported as warnings rather than silently
repaired.

After replacement, a directory-sync, RCS or reload failure may mean the new
file is already installed. Read the error and inspect the destination before
retrying. If a private recovery file is reported, reconcile it with the live
file and remove the copy when no longer needed. Recovery creation may fail;
do not assume a recovery copy exists without checking its reported path.

Current history uses a caller cache directory and basename-based archive names.
For alternate files, specify separate backup directories to avoid collisions.
Conventional persistent RCS placement and recovery of the original bytes before
replacement are planned, not available guarantees today.
