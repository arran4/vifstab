---
title: vifstab — Linux fstab verification
---
**Experimental, pre-release.** Start with read-only verification or disposable files. Do not rely on current RCS history to recover a real system file.

Build from source with Go 1.25 or newer, then run:

```sh
go build -o vifstab ./cmd/vifstab
./vifstab verify --file ./example.fstab
```

See [usage and safety](USER-GUIDE.md), [save limitations](SAVE-SAFETY.md) and [capture privacy](CAPTURE-PRIVACY.md). Report problems at [GitHub issues](https://github.com/arran4/vifstab/issues).
