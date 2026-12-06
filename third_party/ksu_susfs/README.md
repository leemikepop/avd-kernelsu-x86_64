# ksu_susfs (vendored)

The `ksu_susfs` userspace tool of SUSFS, unmodified, from
[simonpunk/susfs4ksu](https://gitlab.com/simonpunk/susfs4ksu) branch `gki-android15-6.6`, commit
[`6937dd3a4e84b01159949e737cb0d1c448f105f0`](https://gitlab.com/simonpunk/susfs4ksu/-/tree/6937dd3a4e84b01159949e737cb0d1c448f105f0/ksu_susfs/jni)
(2026-09-15), directory `ksu_susfs/jni/`. License: GPL-3.0, see [LICENSE](LICENSE) (the
repository's own license; the rest of avd-kernelsu-x86_64 is Apache-2.0).

`scripts/build_ksu_susfs.sh` builds it for x86_64 Android, and the `kernelsu-next-susfs` module zip
installs it as `/data/adb/ksu/bin/ksu_susfs`, the path SUSFS front-ends call.

## Why this commit

It is the last one whose commands and payload structs match the guard LKM of the preview
(`kernel/susfs/susfs_abi.h`, SUSFS v2.3.0): same command ids, same struct layouts, and the fixed
`KSTAT_SPOOF_CTIME_TV_SEC` bit (`1 << 8`). Later commits add `set_priority_uid_filter` and
`set_sus_path_uid_filter` (v2.4.0), which the LKM does not implement. When the preview moves to a
newer SUSFS, compare `susfs_abi.h` with the tool's sources again before updating this copy.

Upstream builds it with `ndk-build` for `arm64-v8a` only (`Application.mk`, `Android.mk`, kept here
for reference); nothing in the source is architecture specific.
