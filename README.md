# KernelSU LKM for Android Studio AVDs (x86_64)

Root a **stock** Android Studio emulator image with [KernelSU](https://github.com/tiann/KernelSU) or
[KernelSU-Next](https://github.com/KernelSU-Next/KernelSU-Next) in LKM mode. The kernel is never replaced:
only the system image's `ramdisk.img` is patched to load `kernelsu.ko` at boot.

> Looking for the old approach that rebuilds the whole GKI kernel (`bzImage`), or for arm64 hosts?
> It lives on the [`legacy-gki-build`](../../tree/legacy-gki-build) branch.

## Usage

Requires Python 3.8+ and an x86_64 AVD whose kernel is listed under [Supported AVDs](#supported-avds).
Get `avd-ksu.py` first, then follow the one section that matches your case; each has every step in order.

| Case | Section |
| :--- | :--- |
| KernelSU (4 KB and 16 KB images) | [KernelSU](#kernelsu) |
| KernelSU-Next on a 4 KB image | [KernelSU-Next](#kernelsu-next) |
| KernelSU-Next on a 16 KB page-size image | [KernelSU-Next on 16 KB images](#kernelsu-next-on-16-kb-images) |
| KernelSU-Next + SUSFS (preview) | [Preview: KernelSU-Next + SUSFS](#preview-kernelsu-next--susfs-kernelsu-next-susfs) |
| Root the SDK image itself, also when started from Android Studio | [Alternative: patch the SDK ramdisk in place](#alternative-patch-the-sdk-ramdisk-in-place) |

16 KB page-size images are the `google_apis_playstore_ps16k` ones (API 35, 36.0, 37.1, 37.2);
`patch` with a KernelSU-Next variant prints a note when it detects one.

All sections except the last write the patched ramdisk to its own file (`--out`) and boot it with
`-ramdisk`, which leaves the SDK's `ramdisk.img` untouched (see [How patching works](#how-patching-works)).
The examples use one AVD per API level named `API<level>-GAPPS` (e.g. `API33-GAPPS`, `API36.0-GAPPS`,
`API36.1-GAPPS`; keep `.0`/`.1` because 36.0 and 36.1 use different kernels). Use your AVD's name from
`python avd-ksu.py list`.

### Get `avd-ksu.py`

`avd-ksu.py` is a single file with no dependencies beyond the Python standard library. Download it
from the [latest release](../../releases/latest) (every release attaches it), or clone this repository.

```sh
# macOS / Linux
curl -LO https://github.com/leemikepop/avd-kernelsu-x86_64/releases/latest/download/avd-ksu.py
```

```powershell
# Windows (PowerShell)
Invoke-WebRequest https://github.com/leemikepop/avd-kernelsu-x86_64/releases/latest/download/avd-ksu.py -OutFile avd-ksu.py
```

### KernelSU

```sh
python avd-ksu.py list                                   # AVDs, kernels, ramdisk state
python avd-ksu.py patch --avd API35-GAPPS --out ksu-API35.img
emulator -avd API35-GAPPS -ramdisk ksu-API35.img -no-snapshot-load
# install and open the KernelSU manager APK of the same version, close the emulator, start it again:
emulator -avd API35-GAPPS -ramdisk ksu-API35.img -no-snapshot-load
```

The manager shows *Working (LKM)*; apps can request root. Without `--version`, `patch` uses the newest
KernelSU release; add e.g. `--version v3.3.1` to pin one. Use the manager APK of that same upstream
version ([KernelSU releases](https://github.com/tiann/KernelSU/releases)). `-no-snapshot-load` makes it a
cold boot: a Quick Boot snapshot would restore the old state. KernelSU v3.3.1 works on 16 KB images with
the same steps.

### KernelSU-Next

```sh
python avd-ksu.py list                                   # AVDs, kernels, ramdisk state
python avd-ksu.py patch --avd API35-GAPPS --variant kernelsu-next --version v3.4.2 --out ksun-API35.img
emulator -avd API35-GAPPS -ramdisk ksun-API35.img -no-snapshot-load
# install and open the KernelSU-Next manager APK v3.4.2, close the emulator, start it again:
emulator -avd API35-GAPPS -ramdisk ksun-API35.img -no-snapshot-load
```

The manager shows *Working (LKM)*; apps can request root. The manager APK must be the same upstream version
as `--version` ([KernelSU-Next releases](https://github.com/KernelSU-Next/KernelSU-Next/releases)). On a
16 KB page-size image, use the next section instead.

### KernelSU-Next on 16 KB images

KernelSU-Next's manager APK ships `libksud.so` (the binary it installs as `/data/adb/ksud`) with 4 KB
aligned LOAD segments, which cannot run on a 16 KB page-size image. Without `/data/adb/ksud` there is no
`su`, no boot stages, and the manager cannot get root itself, so it cannot grant root to anything either.
The releases therefore attach a 16 KB aligned build, `ksud-<variant>-<version>-x86_64-linux-android`,
and `avd-ksu.py ksud` installs it from adb shell. That one step needs root for adb shell, i.e. a ramdisk
patched with `--allow-shell`:

```sh
python avd-ksu.py patch --avd API37.1-GAPPS --variant kernelsu-next --allow-shell --out ksun-shell.img
python avd-ksu.py patch --avd API37.1-GAPPS --variant kernelsu-next --out ksun.img
emulator -avd API37.1-GAPPS -ramdisk ksun-shell.img -no-snapshot-load
# install and open the KernelSU-Next manager APK of the same version, then:
python avd-ksu.py ksud --variant kernelsu-next   # installs /data/adb/ksud (same --version as the patch)
# close the emulator, then from now on:
emulator -avd API37.1-GAPPS -ramdisk ksun.img -no-snapshot-load
```

After that, the manager works (Superuser and Module pages), apps can request root, and adb shell has no
root again (`ksud` stays installed in `/data`). Keep using `ksun-shell.img` instead if you want
`adb shell su`. The manager APK may still warn that it is not 16 KB compatible; it runs in the page-size
compatibility mode. For the SUSFS preview on a 16 KB image, see the second block of the next section.

### Preview: KernelSU-Next + SUSFS (`kernelsu-next-susfs`)

KernelSU-Next with the x86_64 port of the SUSFS guard LKM (`susfs_guard_lkm.ko`). It is **not an upstream
release**: it is built from the `susfs-x64-avd` branch of
[leemikepop/KernelSU-Next](https://github.com/leemikepop/KernelSU-Next/tree/susfs-x64-avd), and its
releases are prereleases tagged `kernelsu-next-susfs-v<describe>`, e.g. `kernelsu-next-susfs-v3.4.2-108-gfe10a39f`.
Its kernel module needs a newer manager than KernelSU-Next v3.4.2, so each release attaches the official
KernelSU-Next CI manager build of the upstream commit the branch is based on; use that APK. The
`avd-ksu.py` attached to any release (stable or preview) knows this variant; with
`--variant kernelsu-next-susfs` it picks the newest preview prerelease.

```sh
python avd-ksu.py patch --avd API36.0-GAPPS --variant kernelsu-next-susfs --out ksun-susfs-API36.0.img
emulator -avd API36.0-GAPPS -ramdisk ksun-susfs-API36.0.img -no-snapshot-load
# install and open the release's manager APK, close the emulator, start it again:
emulator -avd API36.0-GAPPS -ramdisk ksun-susfs-API36.0.img -no-snapshot-load
# grant root to Shell in the manager (or patch with --allow-shell), then:
python avd-ksu.py susfs                         # install the SUSFS module, load it now and at every boot
python avd-ksu.py susfs --remove                # unload, uninstall
```

On a 16 KB image, do the one-time `ksud` step of
[KernelSU-Next on 16 KB images](#kernelsu-next-on-16-kb-images) with this variant, and run `susfs` while
booted from the `--allow-shell` ramdisk (it needs root for adb shell):

```sh
python avd-ksu.py patch --avd API37.1-GAPPS --variant kernelsu-next-susfs --allow-shell --out ksun-susfs-shell.img
python avd-ksu.py patch --avd API37.1-GAPPS --variant kernelsu-next-susfs --out ksun-susfs.img
emulator -avd API37.1-GAPPS -ramdisk ksun-susfs-shell.img -no-snapshot-load
# install and open the release's manager APK, then:
python avd-ksu.py ksud --variant kernelsu-next-susfs
# close the emulator, start it again from the same ramdisk, then:
emulator -avd API37.1-GAPPS -ramdisk ksun-susfs-shell.img -no-snapshot-load
python avd-ksu.py susfs
# close the emulator, then from now on:
emulator -avd API37.1-GAPPS -ramdisk ksun-susfs.img -no-snapshot-load
```

On A13 (API 33) and A14 (API 34) SUSFS hides paths only partially. Details, `--legacy` and test results:
[SUSFS preview details](#susfs-preview-details).

### Alternative: patch the SDK ramdisk in place

Without `--out`, `patch` replaces the SDK `ramdisk.img` (original kept as `ramdisk.img.stock`), so the AVD
is rooted even when started from Android Studio, and so is every other AVD on that image.

```sh
python avd-ksu.py patch --avd API35-GAPPS          # any --variant / --version / --allow-shell as above
# cold boot (Device Manager > Cold Boot Now, or emulator -no-snapshot-load), install and open the
# manager APK, close the emulator and cold-boot it again
python avd-ksu.py status --avd API35-GAPPS         # kernel and ramdisk state of the AVD's image
python avd-ksu.py restore --avd API35-GAPPS        # put the stock ramdisk back, then cold boot
```

A ramdisk already patched by rootAVD/Magisk is detected through its `ramdisk.img.backup`, which is used as
the stock source. For KernelSU-Next on a 16 KB image, the `ksud` step works the same way: patch with
`--allow-shell`, run `ksud`, then patch again without `--allow-shell`.

### Tips

- Prefer restarting the emulator over rebooting inside Android: Android Emulator 37.2.13 on Windows
  can crash or hang during an in-guest reboot (`adb reboot`, power menu), with or without root.
- Always start the rooted AVD from the command line with `-ramdisk`; starting it from Android Studio's
  Device Manager boots the stock ramdisk (no root, nothing broken).
- `adb shell su` is denied until you grant the Shell app in the manager. Add `--allow-shell` when
  patching to allow it from the start (convenient for testing; KernelSU-Next on 16 KB images needs it
  once, see above).
- Re-run `patch` after updating the system image in SDK Manager: a new image revision can come with a
  new kernel, and `patch` refuses kernels it has no module for.
- For Android 16 API 36.1 with LSPosed/Zygisk, give the AVD at least 4096 MB RAM.

## Supported AVDs

| AVD | Kernel | Build ID |
| :--- | :--- | :--- |
| Android 13 (API 33, API 33-ext5) | `5.15.119-android13-8` | 10871489 |
| Android 13 (API 33-ext4) | `5.15.41-android13-8` | 8747247 |
| Android 14 (API 34) | `6.1.23-android14-4` | 9964412 |
| Android 15 (API 35, API 35-ext14) | `6.6.30-android15-8` | 11987101 |
| Android 15 (API 35-ext15, API 35 16 KB page size) | `6.6.50-android15-8` | 12525588 |
| Android 16 (API 36.0) | `6.6.66-android15-8` | 13070261 |
| Android 16 (API 36.0, 16 KB page size) | `6.6.66-android15-8` | 13812146 |
| Android 16 QPR (API 36.1) | `6.12.38-android16-5` | 13996879 |
| Android 17 (API 37.0), and API 37.2 16 KB page size | `6.12.81-android16-6` | 16167562 |
| Android 17 (API 37.1, 16 KB page size) | `6.12.69-android16-6` | 15053784 |

The 16 KB images (`google_apis_playstore_ps16k`) boot an x86_64 kernel with `page_shift=14`. From
API 36.1 on that is the same binary as the 4 KB image's; API 35 and 36.0 have their own builds, listed
above.
KernelSU v3.3.1 works on 16 KB images as usual. KernelSU-Next needs one extra setup step there, see
[KernelSU-Next on 16 KB images](#kernelsu-next-on-16-kb-images).

x86_64 `google_apis_playstore` images at their latest SDK revision. Other variants of the same API level
(`google_apis`, `default`, `*_ps16k`, `-extNN`) may ship a different kernel; `avd-ksu.py list` shows yours
and `patch` refuses kernels that are not in the table. Minimum upstream versions: **KernelSU v3.3.0**, **KernelSU-Next v3.4.0**.

## Why per-AVD modules

x86_64 GKI kernels have no KMI stability guarantee, and the LKMs attached to upstream releases are built
from the latest DDK source. On some AVD kernels they fail to load (A14) or trip kCFI and panic (A15).
This repository builds `kernelsu.ko` for each AVD kernel against the **exact** `kernel/common` revision
named in that kernel's Android CI build manifest, with the kernel's own config (read from `kernel-ranchu`,
`CONFIG_IKCONFIG=y`) and the matching DDK clang.

## How patching works

On first use `avd-ksu.py` downloads the `kernelsu.ko` for your AVD's kernel and the `ksud` / `ksuinit`
binaries for your host from this repository's [Releases](../../releases) (verified against `SHA256SUMS`)
and caches them in `~/.cache/avd-ksu` (override with `AVD_KSU_CACHE`). Without `--version` it uses the
newest stable release of the chosen variant: `kernelsu-vX.Y.Z` or `kernelsu-next-vX.Y.Z` (for the
`kernelsu-next-susfs` preview, which only has prereleases, the newest prerelease).

The SDK's `ramdisk.img` is shared by **every AVD that uses the same system image**. Writing the patched
ramdisk to its own file (`--out`) leaves the SDK untouched, so stock and rooted AVDs can live side by side
and undoing it is just booting without `-ramdisk`. That is why the usage examples use `--out` + `-ramdisk`;
the [in-place mode](#alternative-patch-the-sdk-ramdisk-in-place) is the exception.

## SUSFS preview details

`susfs` needs `adb` (from the SDK's `platform-tools`) and root for the shell. It installs the release's
`susfs-module-kernelsu-next-susfs-<version>.zip`, a KernelSU module that holds the SUSFS build of every
supported AVD kernel and at each boot loads the one whose kernel release matches exactly
(`ksud insmod`, at post-fs-data, retried at service). The module shows up in the manager's module list,
where it can be disabled or removed, and its card shows whether the load worked (details in
`/data/adb/modules/susfs_guard_lkm_avd/load.log`). Installing the zip from the manager works as well; it
then loads after the next restart. `--legacy` keeps the older way for releases without the zip: copy the
matching `.ko` to `/data/adb` and load it from `/data/adb/post-fs-data.d/50-susfs-guard.sh` (installing
the module removes that script).

`ksud susfs version` / `support` show SUSFS's state; rules are set through the module's interfaces
(SUSFS supercalls as used by `ksu_susfs`, and procfs files such as `/proc/susfs_path`). No `susfs` CLI
is installed: manager modules that bring their own arm64 `ksu_susfs` binary do not run on x86_64.

Tested on temporary AVDs (root, `susfs` install, autoload after a cold boot, `--remove`, a hidden path
as seen by an app, `uname` spoofing):

| AVD | Status |
| :--- | :--- |
| A15 (API 35), A16 (API 36.0), A16 QPR (API 36.1), A17 (API 37.0) | everything works |
| A13 (API 33), A14 (API 34) | root and SUSFS load, but only partial hiding: `stat`/`open`/`access`/`statx` return `ENOENT`, while `O_PATH` opens, `mkdir` (`EEXIST`) and directory listings still reveal the path. These kernels have no IBT, and SUSFS's x86_64 syscall hooks need an `endbr64`/`__fentry__` landing pad, so its opath, kstat and create layers stay off |
| 16 KB images (API 35, 36.0, 37.1, 37.2) | works after the one-time `avd-ksu.py ksud --variant kernelsu-next-susfs` step of [KernelSU-Next on 16 KB images](#kernelsu-next-on-16-kb-images) (tested on API 36.0 16 KB: root, `susfs` install, autoload with a ramdisk without `--allow-shell`). `susfs` needs root for adb shell, so run it while booted from the `--allow-shell` ramdisk |

## Releases

Each release corresponds to one upstream version and is tagged `<variant>-<version>`, e.g.
`kernelsu-v3.3.1`, `kernelsu-next-v3.4.2`. Assets:

| Asset | Content |
| :--- | :--- |
| `<target>_<variant>-<version>_kernelsu.ko` | LKM for one AVD kernel |
| `<target>_kernelsu-next-susfs-<version>_susfs_guard_lkm.ko` | SUSFS guard LKM (`kernelsu-next-susfs` only) |
| `susfs-module-kernelsu-next-susfs-<version>.zip` | the same LKMs as a KernelSU module that loads the matching one at boot (`kernelsu-next-susfs` only) |
| `KernelSU_Next_*.apk` | official upstream CI manager build (`kernelsu-next-susfs` only) |
| `ksud-<variant>-<version>-<triple>[.exe]` | host `ksud` (Windows, Linux, macOS) used for `boot-patch` |
| `ksuinit-x86_64-<variant>-<version>` | `ksuinit` placed into the ramdisk as `/init` |
| `avd-targets.json`, `avd-ksu.py`, `SHA256SUMS` | target list, patch tool, checksums |

KernelSU host tools come from the upstream release; KernelSU-Next does not publish host `ksud`
or `ksuinit-x86_64`, so they are built here from the same tag.

## Workflows

- **Build AVD LKMs** (`build-lkm.yml`): any upstream tag, branch or commit → artifacts.
- **Release AVD LKMs** (`release-lkm.yml`): an upstream `vX.Y.Z` tag → GitHub Release.

Per target, CI:

1. reads `kernel-ranchu` straight out of the Google system image zip with HTTP range requests and checks
   its version string against `.github/avd-targets.json`;
2. takes the `kernel/common` revision from `ci.android.com` manifest of that Build ID and downloads that
   revision as a tarball;
3. builds in `ghcr.io/ylarod/ddk-min:<kmi>` with the kernel's own config
   ([`scripts/build-lkm.sh`](scripts/build-lkm.sh)), keeping `CONFIG_RUST=y` code generation even though
   the image has no `rustc` (it changes kCFI hashing and function entry padding);
4. applies the target's patches from [`patches/`](patches/) and fails if the config drifts from the device;
5. checks the module with [`scripts/x86_icall_windows.py`](scripts/x86_icall_windows.py): on 6.2+
   kernels no indirect call may have bytes in front of it that the kernel could take for a kCFI
   sequence and rewrite at load time (see `x86_64-kcfi-icall-trampoline.patch` below).

Local build (Docker): `scripts/build-target.sh <target> <kernelsu|kernelsu-next> <upstream-repo> <ref> <work-dir>`.

### Patches

Applied in the order listed in `.github/avd-targets.json`. A patch that upstream has already merged
applies in reverse and is skipped.

- `x86_64-seccomp-skip.patch` (A13, A14; merged upstream as
  [tiann/KernelSU#3966](https://github.com/tiann/KernelSU/pull/3966), not in a release yet): the
  `do_syscall_64` replacement re-read the syscall number even when seccomp had denied the syscall, so
  the syscall ran anyway. This affects upstream v3.3.0 and v3.3.1 on kernels < 5.16.
- `x86_64-do_syscall_64-fallback.patch` / `x86_64-do_syscall_64-fallback-ksun.patch` (A14 only;
  merged upstream as [tiann/KernelSU#3963](https://github.com/tiann/KernelSU/pull/3963), not in a
  release yet): the 6.1.23 AVD kernel has neither `x64_sys_call` nor commit fb13b11d, but upstream
  only falls back to replacing `do_syscall_64` on kernels < 5.16, so the module loads but its syscall
  hooks never fire. The two files are the upstream commits themselves (tiann `02ffbd44`,
  KernelSU-Next `2d391b91`, which differ in one `CONFIG_X86_X32_ABI` condition), so each is skipped
  automatically once a release contains it.
- `x86_64-kcfi-icall-trampoline.patch` (A15, A16, A17; not upstream yet): on 6.2+ x86_64 kernels
  `module_finalize()` rewrites the four bytes after a `41 ba` / `eb 0c` found 14 bytes in front of
  any indirect call, taking it for the kCFI caller sequence. In front of a `__nocfi` call those bytes
  are arbitrary, and in six places they come from a relocation, so they depend on where the module was
  loaded: in `ksu_hook_execve_common()` an unlucky load (estimated at most 1 in 32768) would corrupt the
  code before the call to the original `execve`. The patch routes every unchecked call through one
  `noinline __nocfi` trampoline, `ksu_icall8()`, whose call has fixed bytes in front of it.

## Adding an AVD kernel

`python scripts/check_images.py` reads the kernel release of every current x86_64 Play Store image
(API 33 and later) from Google's sys-img repository, fetching only each zip's `kernel-ranchu`, and lists
the ones no target covers.

1. Add an entry to `.github/avd-targets.json`: `kernel_release` and `build_id` from
   `python avd-ksu.py list`, `kmi`, and `probe_image` (zip name in Google's
   [sys-img repository](https://dl.google.com/android/repository/sys-img/google_apis_playstore/sys-img2-3.xml)).
2. Run **Build AVD LKMs** for that target and boot-test it on a dedicated test AVD
   (boot 1 wipes the AVD's user data):
   `ALLOW_WIPE=1 scripts/boot-test.sh <test-avd> <patched-ramdisk.img> <manager.apk> <package> <out-dir>`.

## Credits

- [5ec1cff, "在 AVD 上使用 KernelSU"](https://5ec1cff.github.io/my-blog/2024/01/16/avd-ksu/) and the
  x86_64 LKM work in KernelSU [#3562](https://github.com/tiann/KernelSU/pull/3562) / [#3570](https://github.com/tiann/KernelSU/pull/3570).
- [nzaar9/avd-kernelsu](https://github.com/nzaar9/avd-kernelsu) for early release packaging ideas.
- DDK images by [Ylarod](https://github.com/Ylarod).

## License

- This repository (scripts, workflows, `avd-ksu.py`, docs) is [Apache-2.0](LICENSE).
- [`patches/`](patches/) modify KernelSU's `kernel/` directory and are
  [GPL-2.0-only](patches/LICENSE), like the code they change.
- Release assets keep their upstream licenses: `*_kernelsu.ko` is GPL-2.0-only, and `ksud` /
  `ksuinit` are GPL-3.0-or-later. Each release's notes link the exact upstream commit, patches,
  `kernel/common` commit and build scripts used to build it.
