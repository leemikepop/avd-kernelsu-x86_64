# KernelSU Next + SUSFS (preview)

KernelSU-Next with the x86_64 port of the SUSFS guard LKM (`susfs_guard_lkm.ko`). It is **not an upstream
release**: it is built from the `susfs-x64-avd` branch of
[leemikepop/KernelSU-Next](https://github.com/leemikepop/KernelSU-Next/tree/susfs-x64-avd), and its
releases are prereleases tagged `kernelsu-next-susfs-v<describe>`, e.g. `kernelsu-next-susfs-v3.4.2-110-g2eed7e95`.
Its kernel module needs a newer manager than KernelSU-Next v3.4.2, so each release attaches the official
KernelSU-Next CI manager build of the upstream commit the branch is based on; use that APK. With
`--variant kernelsu-next-susfs`, `avd-ksu` picks the newest preview prerelease.

SUSFS ships as a KernelSU module zip, `susfs_guard_lkm_avd-x86_64-<version>.zip`, attached to the
release. It also installs the `ksu_susfs` command-line tool for setting rules
([details](#setting-susfs-rules-ksu_susfs)). On a 4 KB image, install it from the manager like any other module:

```sh
avd-ksu patch --avd API36.0-GAPPS --variant kernelsu-next-susfs --out ksun-susfs-API36.0.img
emulator -avd API36.0-GAPPS -ramdisk ksun-susfs-API36.0.img -no-snapshot-load
# install and open the release's manager APK, then restart once (manager > Reboot)
# copy the release's module zip to the AVD's Download folder (no root needed):
avd-ksu susfs --push
# manager > Module > + > Downloads > susfs_guard_lkm_avd-x86_64-....zip > OK, then Reboot
```

The module card then shows the result, e.g. *SUSFS v2.3.0 loaded (a16-api36.0-6.6.ko, post-fs-data)*,
and the module loads at every boot. Disable or uninstall it from the manager. Instead of `susfs --push`
you can download the zip from the release page and drag it onto the emulator window (it lands in
Download). Without the manager, `avd-ksu susfs` installs the same zip from the command line and
loads it right away, and `avd-ksu susfs --remove` removes it; both need root for adb shell
(grant Shell in the manager, or patch with `--allow-shell`).

On a 16 KB image the manager cannot install or list modules (see [KernelSU-Next on 16 KB images](command-line.md#kernelsu-next-on-16-kb-images)), so do the
one-time `ksud` step and install SUSFS from the command line while booted from the `--allow-shell`
ramdisk:

```sh
avd-ksu patch --avd API37.1-GAPPS --variant kernelsu-next-susfs --allow-shell --out ksun-susfs-shell.img
avd-ksu patch --avd API37.1-GAPPS --variant kernelsu-next-susfs --out ksun-susfs.img
emulator -avd API37.1-GAPPS -ramdisk ksun-susfs-shell.img -no-snapshot-load
# install and open the release's manager APK, then:
avd-ksu ksud --variant kernelsu-next-susfs
# close the emulator, start it again from the same ramdisk, then install the SUSFS module and
# load it (remove it later with: avd-ksu susfs --remove):
emulator -avd API37.1-GAPPS -ramdisk ksun-susfs-shell.img -no-snapshot-load
avd-ksu susfs
# close the emulator, then from now on:
emulator -avd API37.1-GAPPS -ramdisk ksun-susfs.img -no-snapshot-load
```

On A13 (API 33) and A14 (API 34) SUSFS hides paths only partially. Details and test results:
[SUSFS preview details](#details).

## Details

The release's `susfs_guard_lkm_avd-x86_64-<version>.zip` is a KernelSU module (id
`susfs_guard_lkm_avd`) that holds the SUSFS build of every supported AVD kernel and at each boot loads
the one whose kernel release matches exactly (`ksud insmod`, at post-fs-data, retried at service). Its
card in the manager's module list shows whether the load worked (details in
`/data/adb/modules/susfs_guard_lkm_avd/load.log`), and the module can be disabled or uninstalled there.

`avd-ksu susfs` needs `adb` (from the SDK's `platform-tools`):

- `--push` copies the zip to `/sdcard/Download` for installing it from the manager (no root needed;
  refused on 16 KB images, where the manager cannot install modules).
- Without options it installs the zip with `/data/adb/ksud module install` and loads the module right
  away; `--remove` unloads and uninstalls it. Both need root for adb shell.

### Setting SUSFS rules: `ksu_susfs`

The module also installs `ksu_susfs`, SUSFS's own command-line tool built for x86_64, as
`/data/adb/ksu/bin/ksu_susfs` (on root's `PATH`). It is the unmodified upstream source in
[`third_party/ksu_susfs`](../third_party/ksu_susfs) (GPL-3.0), pinned to the commit that matches this
SUSFS version. Run it as root:

```sh
adb shell su -c 'ksu_susfs show version'          # v2.3.0
adb shell su -c 'ksu_susfs add_sus_path /data/local/tmp/secret'
adb shell su -c "ksu_susfs set_uname default '#1 SMP PREEMPT'"
adb shell su -c 'ksu_susfs'                       # all commands
```

- Rules last until the next boot. To keep them, put the commands in a boot script, for example
  `/data/adb/service.d/susfs-rules.sh`.
- Hiding rules apply to apps, not to `adb shell`: `add_sus_path` and `add_sus_map` hide from app
  processes (uid 10000 and up) that KernelSU unmounts, so an `ls` from adb still shows the path.
- The tool has the commands of SUSFS v2.3.0 only: v2.4.0's `set_priority_uid_filter` and
  `set_sus_path_uid_filter` are not in it (it prints its usage). On A13/A14 the kstat layer is off (see
  the table below), so `sus_kstat` rules have no effect there.
- The module puts the tool back at every boot if another module deletes or replaces it, and removes it
  when the module is uninstalled.
- SUSFS front-ends (WebUI modules that call `ksu_susfs`) checked in 2026-12 still refuse x86_64 in their
  own install scripts, so they don't work here yet.
- For tools that manage rules (front-ends, scripts): [`docs/susfs-interface.md`](susfs-interface.md)
  describes the CLI, the `/proc/susfs_*` nodes that list and remove rules, and the boot hook directory
  where rules are applied at every boot.

`ksud susfs version` / `support` also show SUSFS's state.

Tested on temporary AVDs (root, `susfs` install, autoload after a cold boot, `--remove`, a hidden path
as seen by an app, `uname` spoofing; on API 36.0 also `susfs --push`, install from the manager and
autoload after a Reboot from the manager; `ksu_susfs` on API 36.0: `show`, `set_uname`, restored after
being deleted or replaced, removed with the module):

| AVD | Status |
| :--- | :--- |
| A15 (API 35), A16 (API 36.0), A16 QPR (API 36.1), A17 (API 37.0) | everything works |
| A13 (API 33), A14 (API 34) | root and SUSFS load, but only partial hiding: `stat`/`open`/`access`/`statx` return `ENOENT`, while `O_PATH` opens, `mkdir` (`EEXIST`) and directory listings still reveal the path. These kernels have no IBT, and SUSFS's x86_64 syscall hooks need an `endbr64`/`__fentry__` landing pad, so its opath, kstat and create layers stay off |
| 16 KB images (API 35, 36.0, 37.1, 37.2) | works after the one-time `avd-ksu ksud --variant kernelsu-next-susfs` step of [KernelSU-Next on 16 KB images](command-line.md#kernelsu-next-on-16-kb-images) (tested on API 36.0 and 37.1 16 KB: root, `susfs` install, autoload with a ramdisk without `--allow-shell`). Install SUSFS with `avd-ksu susfs` from the `--allow-shell` ramdisk: the manager's module page fails there (install error 139, empty module list) |
