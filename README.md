# KernelSU LKM for Android Studio AVDs (x86_64)

Root a **stock** Android Studio emulator image with [KernelSU](https://github.com/tiann/KernelSU),
[KernelSU-Next](https://github.com/KernelSU-Next/KernelSU-Next),
[FinaSU](https://github.com/LyraVoid/FinaSU) or [BakaSU](https://github.com/Baka-SU/BakaSU) in LKM mode. The kernel is never replaced:
only the system image's `ramdisk.img` is patched to load `kernelsu.ko` at boot.

> Looking for the old approach that rebuilds the whole GKI kernel (`bzImage`), or for arm64 hosts?
> It lives on the [`legacy-gki-build`](../../tree/legacy-gki-build) branch.

## Why per-AVD modules

x86_64 GKI kernels have no KMI stability guarantee, and the LKMs attached to upstream releases are built
from the latest DDK source. On some AVD kernels they fail to load (A14) or trip kCFI and panic (A15).
This repository builds `kernelsu.ko` for each AVD kernel against the **exact** `kernel/common` revision
named in that kernel's Android CI build manifest, with the kernel's own config (read from `kernel-ranchu`,
`CONFIG_IKCONFIG=y`) and the matching DDK clang.

## Supported AVDs

| AVD | Kernel | Build ID |
| :--- | :--- | :--- |
| Android 13 (API 33) | `5.15.119-android13-8` | 10871489 |
| Android 13 (API 33-ext4) | `5.15.41-android13-8` | 8747247 |
| Android 14 (API 34) | `6.1.23-android14-4` | 9964412 |
| Android 15 (API 35) | `6.6.30-android15-8` | 11987101 |
| Android 15 (API 35-ext15), and API 35 16 KB page size | `6.6.50-android15-8` | 12525588 |
| Android 16 (API 36.0) | `6.6.66-android15-8` | 13070261 |
| Android 16 (API 36.0, 16 KB page size) | `6.6.66-android15-8` | 13812146 |
| Android 16 QPR (API 36.1) | `6.12.38-android16-5` | 13996879 |
| Android 17 (API 37.0), and API 37.2 16 KB page size | `6.12.81-android16-6` | 16167562 |
| Android 17 (API 37.1, 16 KB page size) | `6.12.69-android16-6` | 15053784 |

The 16 KB images (`google_apis_playstore_ps16k`) boot with `page_shift=14`, most of them the same kernel
binary as a 4 KB image (API 36.0 16 KB has its own build).
**KernelSU-Next on 16 KB images needs one extra step**: its manager APK ships `libksud.so` (the
`/data/adb/ksud` binary) without 16 KB-aligned LOAD segments, so the manager cannot install ksud there
and there is no `su`. This repository's KernelSU-Next and SUSFS releases attach a 16 KB aligned on-device
ksud: after the first boot run `python avd-ksu.py ksud --variant kernelsu-next` (or the GUI's *Install
16 KB ksud*), then cold-boot again. `patch` enables `--allow-shell` on these images for that step.
KernelSU, FinaSU and BakaSU work on 16 KB images as they are.

x86_64 `google_apis_playstore` (and `_ps16k`) images at their latest SDK revision; the **Boot test**
workflow checks this list against Google's repository (see [Workflows](#workflows)). Other image types
(`google_apis`, `default`) may ship a different kernel; `avd-ksu.py list` shows yours and `patch`
refuses kernels that are not in the table. Minimum upstream versions: **KernelSU v3.3.0**, **KernelSU-Next v3.4.0**, **FinaSU v1.5.0**,
**BakaSU v4.2.0-rc3** (and its `main` branch).

## Usage

Requires Python 3.8+ and an x86_64 AVD.

### Get `avd-ksu.py`

`avd-ksu.py` is a single file with no dependencies beyond the Python standard library. Download it
from the [latest release](../../releases/latest) (every release attaches it), or clone this repository.

```sh
# macOS / Linux
curl -LO https://github.com/imkamaran/avd-kernelsu-x86_64-MultiSU/releases/latest/download/avd-ksu.py
```

```powershell
# Windows (PowerShell)
Invoke-WebRequest https://github.com/imkamaran/avd-kernelsu-x86_64-MultiSU/releases/latest/download/avd-ksu.py -OutFile avd-ksu.py
```

On first use it downloads the `kernelsu.ko` for your AVD's kernel and the `ksud` / `ksuinit` binaries
for your host from this repository's [Releases](../../releases) (verified against `SHA256SUMS`) and
caches them in `~/.cache/avd-ksu` (override with `AVD_KSU_CACHE`). Without `--version` it uses the
newest stable release of the chosen variant: `kernelsu-vX.Y.Z`, `kernelsu-next-vX.Y.Z` or
`finasu-vX.Y.Z` (for the `kernelsu-next-susfs` preview, which only has prereleases, the newest
prerelease). All four variants are released here. `AVD_KSU_REPO=<owner>/<repo>` makes `avd-ksu.py` use
another repository's releases, e.g. `AVD_KSU_REPO=leemikepop/avd-kernelsu-x86_64` for the upstream
project's.

### Recommended: a separate patched ramdisk (`--out` + `-ramdisk`)

The SDK's `ramdisk.img` is shared by **every AVD that uses the same system image**. Writing the patched
ramdisk to its own file leaves the SDK untouched, so stock and rooted AVDs can live side by side and
undoing it is just booting without `-ramdisk`.

Suggested naming: one AVD per API level, `API<level>-GAPPS` (e.g. `API33-GAPPS`, `API34-GAPPS`,
`API35-GAPPS`, `API36.0-GAPPS`, `API36.1-GAPPS`; keep `.0`/`.1` because 36.0 and 36.1 use different kernels).

```sh
python avd-ksu.py list                                   # AVDs, kernels, ramdisk state

# KernelSU (latest release) / KernelSU-Next / FinaSU (pinned versions)
python avd-ksu.py patch --avd API35-GAPPS --out ksu-API35.img
python avd-ksu.py patch --avd API35-GAPPS --variant kernelsu-next --version v3.4.2 --out ksun-API35.img
python avd-ksu.py patch --avd API35-GAPPS --variant finasu --version v1.8.0 --out fina-API35.img

# boot with it (cold boot; a Quick Boot snapshot would restore the old state)
emulator -avd API35-GAPPS -ramdisk ksu-API35.img -no-snapshot-load
```

Then install and open the manager APK of the **same upstream version**, close the emulator and start
it again with the same command. The manager shows *Working (LKM)*; apps can request root.

Tips:

- Prefer restarting the emulator over rebooting inside Android: Android Emulator 37.2.13 on Windows
  can crash or hang during an in-guest reboot (`adb reboot`, power menu), with or without root.
- Always start the rooted AVD from the command line with `-ramdisk`; starting it from Android Studio's
  Device Manager boots the stock ramdisk (no root, nothing broken).
- Keep `-no-snapshot-load` until root works. Without it a Quick Boot snapshot saved before patching
  resumes the old, unrooted system and the patched ramdisk is never used, which looks like "nothing
  happened".
- The kernel version (Settings, `uname -r`) never changes: the stock kernel is kept and only
  `kernelsu.ko` is added, which then hides itself from `/sys/module` and `lsmod`. Check root with
  `adb shell su -c id` instead.
- `adb shell su` is denied until you grant the Shell app in the manager. Add `--allow-shell` when
  patching to allow it from the start (convenient for testing).
- Re-run `patch` after updating the system image in SDK Manager: a new image revision can come with a
  new kernel, and `patch` refuses kernels it has no module for.
- For Android 16 API 36.1 with LSPosed/Zygisk, give the AVD at least 4096 MB RAM.

### Starting the AVD: proxy, DNS and other options

`avd-ksu.py start` starts an AVD with the patched ramdisk and any of these emulator options (the GUI
has the same list under *Start options*, with saved profiles). Every value is checked before the
emulator runs; `--dry-run` prints the command only and `--detach` returns once it is started.

```sh
# rooted, through an intercepting proxy (Burp, mitmproxy) on this computer, with Cloudflare DNS
python avd-ksu.py start --avd API35-GAPPS --ramdisk ksu-API35.img --cold \
    --proxy http://127.0.0.1:8080 --dns 1.1.1.1,1.0.0.1
# headless with more RAM and cores, a slow network, German locale
python avd-ksu.py start --avd API35-GAPPS --ramdisk ksu-API35.img --headless --memory 6144 --cores 6 \
    --netspeed edge --netdelay edge --locale de-DE --timezone Europe/Berlin
# any other emulator option after --
python avd-ksu.py start --avd API35-GAPPS --dry-run -- -camera-back webcam0 -feature -Vulkan
```

| Option | Emulator flag | |
| :--- | :--- | :--- |
| `--proxy http://[user:pass@]host:port` | `-http-proxy` | all guest HTTP(S) traffic through that proxy, as seen from this computer |
| `--dns a,b` | `-dns-server` | up to four DNS servers (IPv4, IPv6 or host names) |
| `--netspeed`, `--netdelay` | `-netspeed`, `-netdelay` | `full`, `lte`, `hsdpa`, `umts`, `edge`, `gprs`, `gsm` … |
| `--cold`, `--no-snapshot-save`, `--no-snapshot` | `-no-snapshot-load`, … | Quick Boot snapshot handling (keep `--cold` while setting up root) |
| `--wipe` | `-wipe-data` | factory reset before booting |
| `--headless`, `--no-boot-anim`, `--no-audio`, `--show-kernel` | `-no-window`, … | window, boot animation, audio, kernel log |
| `--gpu`, `--memory`, `--cores`, `--partition-size` | `-gpu`, `-memory`, `-cores`, `-partition-size` | performance |
| `--timezone`, `--locale` | `-timezone`, `-change-locale` | e.g. `Europe/Berlin`, `en-US` |
| `--camera-back`, `--camera-front`, `--writable-system`, `--port` | … | hardware and advanced |

For an HTTPS-intercepting proxy the guest must trust its CA. With root, install the proxy's CA as a
system certificate (for example with a KernelSU module) rather than as a user certificate, which apps
ignore by default.

### Alternative: patch the SDK ramdisk in place

Without `--out`, `patch` replaces the SDK `ramdisk.img` (original kept as `ramdisk.img.stock`), so the AVD
is rooted even when started from Android Studio, and so is every other AVD on that image.
`python avd-ksu.py restore --avd <name>` puts the stock ramdisk back. A ramdisk already patched by
rootAVD/Magisk is detected through its `ramdisk.img.backup`, which is used as the stock source.
Cold boot once after patching (Device Manager > Cold Boot Now): an older Quick Boot snapshot would
restore the unrooted state. Snapshots saved after that keep root.

```sh
python avd-ksu.py patch --avd API37.0-GAPPS --variant finasu --allow-shell   # no --out
python avd-ksu.py status --avd API37.0-GAPPS                                  # "patched with finasu ..."
```

### Windows: `check-root.bat`

[`scripts/check-root.bat`](scripts/check-root.bat) (also attached to every release) runs the whole
check on Windows: it patches the AVD into a separate `patched-ramdisk.img` (the SDK is not touched),
cold boots it with that ramdisk and no snapshot, waits for the boot (or a kernel panic), and writes
`check-root.log` (patch output, kernel log lines from KernelSU and its preinit, `su -c id`, `ksud`,
installed managers) and `boot-kernel.log` (the whole kernel log) next to itself. The emulator keeps
running afterwards, so the manager can be installed right away.

Double-click it (it lists your AVDs and asks which one; `finasu`, newest release), or pass the AVD,
variant and version:

```bat
check-root.bat Pixel_7 finasu v1.8.0
```

It needs Python on `PATH`, `avd-ksu.py` next to it (or one folder up, as in a clone of this
repository) and the SDK in `%LOCALAPPDATA%\Android\Sdk` (or `ANDROID_SDK_ROOT`).

### Web GUI (`GUI/`)

Prefer clicking to typing? [`GUI/`](GUI/) is a local web control panel on top of `avd-ksu.py`
(Python standard library only): it lists your AVDs and their kernels, lets you pick the root
solution and version, patches (separately or in place), boots with any start options (proxy, DNS,
network speed, headless, RAM/CPU, locale … and saved start profiles), checks root, installs the manager
APK and shows every command's output. Start it with `GUI\start-gui.bat` (Windows),
`./GUI/start-gui.sh` or `python GUI/server.py --open`, then open http://127.0.0.1:8765/.
See [GUI/README.md](GUI/README.md).

![AVD Root Panel: AVD list, patch, run and root check](docs/screenshots/gui-overview.png)

| Root check and live command output | Kernel log | Dark mode |
| :---: | :---: | :---: |
| [![Root check](docs/screenshots/gui-root-check.png)](docs/screenshots/gui-root-check.png) | [![Kernel log](docs/screenshots/gui-kernel-log.png)](docs/screenshots/gui-kernel-log.png) | [![Dark mode](docs/screenshots/gui-dark.png)](docs/screenshots/gui-dark.png) |

<sub>Screenshots from a demo setup with three example AVDs: a supported one (Pixel 7, API 37.0), a 16 KB
image and one whose kernel has no module.</sub>

### Preview: KernelSU-Next + SUSFS (`kernelsu-next-susfs`)

KernelSU-Next with the x86_64 port of the SUSFS guard LKM (`susfs_guard_lkm.ko`). It is **not an upstream
release**: it is built from the `susfs-x64-avd` branch of
[leemikepop/KernelSU-Next](https://github.com/leemikepop/KernelSU-Next/tree/susfs-x64-avd) (set the
repository variable `SUSFS_FORK` to `owner/repo` to build another fork), and its releases are
prereleases tagged `kernelsu-next-susfs-v<describe>`, e.g. `kernelsu-next-susfs-v3.4.2-110-g2eed7e95`.
Its kernel module needs a newer manager than KernelSU-Next v3.4.2, so each release attaches the official
KernelSU-Next CI manager build of the upstream commit the branch is based on (taken from the upstream
project's release of the same preview once that CI artifact has expired). The `avd-ksu.py`
attached to any release (stable or preview) knows this variant; with `--variant kernelsu-next-susfs`
it picks the newest preview prerelease.

```sh
python avd-ksu.py patch --avd API36.0-GAPPS --variant kernelsu-next-susfs --out ksun-susfs-API36.0.img
emulator -avd API36.0-GAPPS -ramdisk ksun-susfs-API36.0.img -no-snapshot-load
# install + open the release's manager APK, restart the emulator, then (AVD running, rooted):
python avd-ksu.py susfs                         # install the SUSFS module, load it now and at every boot
python avd-ksu.py susfs --remove                # unload, uninstall
```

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
| 16 KB images (API 35, 36.0, 37.1, 37.2) | the manager's `libksud.so` is only 4 KB aligned and cannot install `/data/adb/ksud`: run `python avd-ksu.py ksud --variant kernelsu-next-susfs` after the first boot (it installs the release's 16 KB aligned ksud), cold-boot again, then `susfs` works as above |

### FinaSU (`finasu`)

[FinaSU](https://github.com/LyraVoid/FinaSU) is a KernelSU fork with kernel-level `su`, an overlayfs
module system, a built-in Zygisk engine (FolkZygisk), a built-in Shizuku backend (Sui), SUSFS support
and a configurable manager. Its `kernel/` builds the same `kernelsu.ko` with the same x86_64 syscall
dispatcher config (`CONFIG_KSU=m CONFIG_KSU_X86_PATCH_SYSCALL_DISPATCHER=y`) this repository already
uses, and its `ksud` / `ksuinit` are built from source like KernelSU-Next's (FinaSU does not publish
host binaries). So `finasu` is a first-class variant here: per-AVD modules plus host tools, patched
with `avd-ksu.py` exactly like the others.

```sh
python avd-ksu.py patch --avd API35-GAPPS --variant finasu --version v1.8.0 --out fina-API35.img
emulator -avd API35-GAPPS -ramdisk fina-API35.img -no-snapshot-load
```

Then install and open the **FinaSU manager APK of the same version** (`v1.8.0`) from FinaSU's
[releases](https://github.com/LyraVoid/FinaSU/releases), close the emulator and start it again with the
same command, and grant root from the manager as usual. On Windows,
[`scripts/check-root.bat`](#windows-check-rootbat) does the patch, the cold boot and the checks in one
go. To keep root without `-ramdisk`, patch the SDK ramdisk in place instead
(see [Alternative](#alternative-patch-the-sdk-ramdisk-in-place)).

Tested: `finasu-v1.7.0` passes the [boot test](#boot-test) on every target (boot, root, the official
manager installs `ksud`), the 16 KB images included. By hand, `finasu-v1.5.0` rooted an API 37.0
Pixel 7 AVD with the FinaSU manager recognising the module.

Notes:

- The release tags its LKMs `finasu-v<version>` and attaches `ksud` / `ksuinit` built from the same
  FinaSU tag; the manager APK comes from FinaSU's own release, not from this repository.
- The module trusts the **official FinaSU manager** the way FinaSU's own builds do: CI reads the
  signing certificate of the manager APK in FinaSU's release of the same tag
  ([`scripts/apk_cert.py`](scripts/apk_cert.py), checked against `apksigner`) and builds it in as the
  second trusted signature (`KSU_EXPECTED_SIZE2` / `KSU_EXPECTED_HASH2`). Without it the module only
  trusts the upstream KernelSU key, so `su` works but the FinaSU manager shows *Not installed*.
  A manager you build and sign yourself is not trusted.
- On the 6.x kernels (A15, A16, A17) `finasu` applies its own
  [`finasu-x86_64-kcfi-icall-trampoline.patch`](patches/finasu-x86_64-kcfi-icall-trampoline.patch),
  the FinaSU port of `x86_64-kcfi-icall-trampoline.patch` (see [Patches](#patches)), plus
  [`finasu-x86_64-kcfi-icall-v1.6.patch`](patches/finasu-x86_64-kcfi-icall-v1.6.patch) and
  [`finasu-x86_64-kcfi-icall-v1.8.patch`](patches/finasu-x86_64-kcfi-icall-v1.8.patch) for the
  call sites FinaSU v1.6 and v1.8 added (each skipped on older versions by its `Skip-Unless:` header). The KernelSU
  patches in [`patches/`](patches/) target code paths FinaSU has restructured, so they are not used.
  Every target also lists
  [`finasu-preinit-runner-16k-pages.patch`](patches/finasu-preinit-runner-16k-pages.patch), without
  which FinaSU v1.5.x boot-loops on 16 KB page-size images (API 37.1, 37.2). FinaSU v1.6.0 and later
  fix this in their own Kbuild, so the patch's `Skip-If:` header skips it there; CI checks the runner
  is 16 KB aligned either way.
- FinaSU's SUSFS and other hiding features are kernel-capability-gated and share the x86_64
  syscall-hook limitations described above for the older AVD kernels (A13/A14) and the 16 KB images.

### BakaSU (`bakasu`)

[BakaSU](https://github.com/Baka-SU/BakaSU) (formerly ReSukiSU) is a KernelSU downstream with a themed
manager, a built-in SUSFS management tool and multi-manager support. Its `kernel/` has the same
x86_64 tracepoint hooks and syscall dispatcher, so it builds per AVD like the others, with the options
its own DDK workflow uses (`CONFIG_KSU_TRACEPOINT_HOOK=y CONFIG_KSU_MULTI_MANAGER_SUPPORT=y`); `ksud` /
`ksuinit` are built from source (BakaSU publishes no host binaries; its `ksud` needs nightly Rust).

```sh
python avd-ksu.py patch --avd API35-GAPPS --variant bakasu --out baka-API35.img
python avd-ksu.py start --avd API35-GAPPS --ramdisk baka-API35.img --cold
```

Then install and open the **BakaSU manager attached to the same `bakasu-*` release** (the
`*-x86_64-release.apk` or the universal APK) and cold-boot again.

Which BakaSU: its last release candidate, **v4.2.0-rc3** (September; the stable v4.1.0 tag has no
binaries), is months behind its `main` branch, and BakaSU's own README points users at `main` CI builds.
So releases here are built from `main` too, tagged `bakasu-v<describe>`, e.g.
`bakasu-v4.2.0-rc3-121-g6a9851e0`, and attach the manager that BakaSU's *Build Manager* CI built from
that same commit (signed with BakaSU's release key; a newer manager than the module may expect a newer
kernel interface, so use the attached one). They are pre-releases; `avd-ksu.py` picks the newest
(`--version v4.2.0-rc3` still gets the rc3 build, whose manager is on BakaSU's release page). The module
trusts BakaSU's manager key and, with multi-manager support, the official KernelSU manager as well.

BakaSU's Windows `ksud.exe` is built natively with MSVC: the nightly build cross-compiled with MinGW
crashed at startup (0xC0000005), so `patch --variant bakasu` failed on Windows before
`bakasu-v4.2.0-rc3-121-g6a9851e0` / the re-published `bakasu-v4.2.0-rc3`. Every host `ksud` that CI can
run is now started once before release.

BakaSU logs `KernelSU: Initialized with driver version …` when its module loads (not KernelSU's
`welcome to KernelSU …`); the GUI and `check-root.bat` count either as loaded.

On the 6.x kernels `bakasu` applies its own port of the kCFI call trampoline:
[`bakasu-main-x86_64-kcfi-icall-trampoline.patch`](patches/bakasu-main-x86_64-kcfi-icall-trampoline.patch)
for `main` (23 call sites) or
[`bakasu-x86_64-kcfi-icall-trampoline.patch`](patches/bakasu-x86_64-kcfi-icall-trampoline.patch) for
rc3 (19); each one's `Skip-Unless:` header picks the source layout it fits. On A13/A14 rc3 uses
`x86_64-seccomp-skip.patch` / `x86_64-do_syscall_64-fallback.patch` like KernelSU; `main` already has both.

## Releases

Each release corresponds to one upstream version and is tagged `<variant>-<version>`, e.g.
`kernelsu-v3.3.1`, `kernelsu-next-v3.4.2`, `finasu-v1.8.0`, `bakasu-v4.2.0-rc3-121-g6a9851e0`. Assets:

| Asset | Content |
| :--- | :--- |
| `<target>_<variant>-<version>_kernelsu.ko` | LKM for one AVD kernel |
| `<target>_kernelsu-next-susfs-<version>_susfs_guard_lkm.ko` | SUSFS guard LKM (`kernelsu-next-susfs` only) |
| `susfs-module-kernelsu-next-susfs-<version>.zip` | the same LKMs as a KernelSU module that loads the matching one at boot (`kernelsu-next-susfs` only) |
| `KernelSU_Next_*.apk` | official upstream CI manager build (`kernelsu-next-susfs` only) |
| `ksud-<variant>-<version>-<triple>[.exe]` | host `ksud` (Windows, Linux, macOS) used for `boot-patch` |
| `ksud-<variant>-<version>-x86_64-linux-android` | on-device `ksud`, 16 KB aligned, for `avd-ksu.py ksud` (`kernelsu-next`, `kernelsu-next-susfs`) |
| `ksuinit-x86_64-<variant>-<version>` | `ksuinit` placed into the ramdisk as `/init` |
| `avd-targets.json`, `avd-ksu.py`, `SHA256SUMS` | target list, patch tool, checksums |
| `check-root.bat` | Windows: patch, cold boot and root check in one go ([details](#windows-check-rootbat)) |

KernelSU host tools come from the upstream release; KernelSU-Next and FinaSU do not publish host
`ksud` or `ksuinit-x86_64`, so they are built here from the same tag.

## Workflows

- **Build AVD LKMs** (`build-lkm.yml`): any upstream tag, branch or commit → artifacts.
- **Release AVD LKMs** (`release-lkm.yml`): an upstream `vX.Y.Z` tag → GitHub Release. Running it again
  for a published tag replaces its assets and notes in place; with **recreate** it deletes the release
  and tag first and publishes it fresh at the current commit (same tag and file names).
- **Boot test** (`boot-test.yml`): boots published releases on real AVDs, see [below](#boot-test).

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
applies in reverse and is skipped. A patch whose header has a `Skip-If: <file> <regex>` line is also
skipped when `<regex>` already matches `<file>` in the upstream tree (upstream fixed it its own way);
a `Skip-Unless: <file> <regex>` line skips it when `<regex>` does not match (the code it patches is
not in that version).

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
  automatically once a release contains it. See
  [docs/notes/x86_64-syscall-hook-gap-6.1.md](docs/notes/x86_64-syscall-hook-gap-6.1.md).
- `x86_64-kcfi-icall-trampoline.patch` (A15, A16, A17; not upstream yet): on 6.2+ x86_64 kernels
  `module_finalize()` rewrites the four bytes after a `41 ba` / `eb 0c` found 14 bytes in front of
  any indirect call, taking it for the kCFI caller sequence. In front of a `__nocfi` call those bytes
  are arbitrary, and in six places they come from a relocation, so they depend on where the module was
  loaded: in `ksu_hook_execve_common()` an unlucky load (estimated at most 1 in 32768) would corrupt the
  code before the call to the original `execve`. The patch routes every unchecked call through one
  `noinline __nocfi` trampoline, `ksu_icall8()`, whose call has fixed bytes in front of it.
- `finasu-x86_64-kcfi-icall-trampoline.patch` (`finasu` on A15, A16, A17; not upstream yet): the same
  `ksu_icall8()` trampoline for FinaSU, whose kernel tree is laid out differently. It routes FinaSU's
  23 unchecked calls through it: the syscall-table chaining in `hook/syscall_event_bridge.c` and the
  x86_64 dispatcher, the netisolate wrappers, the kallsyms iterators in `infra/symbol_resolver.c`,
  the SELinux hide hooks, and the NoMount mount-view filter's saved `show` / `open` ops.
- `finasu-preinit-runner-16k-pages.patch` (`finasu`, all targets; not upstream yet): FinaSU embeds a
  small "preinit" runner in `kernelsu.ko` and has init exec it at the switch to second-stage init.
  The runner was linked with the default 4 KB segment alignment, so on 16 KB page-size images
  (`page_shift=14`) the exec fails with `-EINVAL` after its point of no return, PID 1 dies
  (`Attempted to kill init! exitcode=0x0000000b`) and the AVD boot-loops. The patch links it with
  `-z max-page-size=16384`, which also works on 4 KB kernels; `build-lkm.sh` now fails the build
  when the runner has a LOAD segment aligned to less than 16 KB.

### Boot test

**Boot test** (`boot-test.yml`, run from the Actions tab) boots every variant's latest release (or a
chosen variant and version) on every target under KVM, with
[`scripts/ci-boot-test.sh`](scripts/ci-boot-test.sh): it unpacks the target's exact Google system image
into a throwaway AVD, patches it with `avd-ksu.py` from the release (as a user would, plus
`--allow-shell`), then follows the README's steps. Boot 1 (fresh data) installs and opens the official
manager APK (and on 16 KB images runs `avd-ksu.py ksud` for KernelSU-Next); boot 2 (cold restart)
checks:

| Check | Pass means |
| :--- | :--- |
| Boot | both boots reach `sys.boot_completed=1` (no boot loop or panic) |
| Root | `su -c id` from `adb shell` gives `uid=0` |
| Manager | `/data/adb/ksud` is installed and runs (the manager installs it only when the module trusts its signature; on 16 KB images `avd-ksu.py ksud` does), and the manager's home screen (read with `uiautomator`) does not say *Not installed* / *Unsupported* |
| SUSFS | `kernelsu-next-susfs` only: `avd-ksu.py susfs` installs and loads the SUSFS module |

With **host: windows** the ramdisk is patched on a Windows runner instead, by `avd-ksu.py` with the
release's `ksud.exe` exactly as on a Windows PC, and the Linux job boots that ramdisk. A documented
limitation would be reported as *known* instead of failing; none is left. Releases'
scripts can be refreshed without a rebuild with **Update release scripts** (`update-release-scripts.yml`).

Last run (2026-11-29, the published releases `kernelsu-v3.3.1`, `kernelsu-next-v3.4.2`,
`kernelsu-next-susfs-v3.4.2-110-g2eed7e95`, `finasu-v1.8.0`, `bakasu-v4.2.0-rc3-121-g6a9851e0`):
**50 of 50 combinations pass** every check that applies, and so does every variant patched on
Windows (`host: windows`, API 37.0 and 37.1).

| Target | `kernelsu` | `kernelsu-next` | `kernelsu-next-susfs` | `finasu` | `bakasu` |
| :--- | :---: | :---: | :---: | :---: | :---: |
| `a13-api33-5.15` | ✅ | ✅ | ✅ (+SUSFS) | ✅ | ✅ |
| `a13-api33-ext4-5.15` | ✅ | ✅ | ✅ (+SUSFS) | ✅ | ✅ |
| `a14-api34-6.1` | ✅ | ✅ | ✅ (+SUSFS) | ✅ | ✅ |
| `a15-api35-6.6` | ✅ | ✅ | ✅ (+SUSFS) | ✅ | ✅ |
| `a15-api35-ext15-6.6` | ✅ | ✅ | ✅ (+SUSFS) | ✅ | ✅ |
| `a16-api36.0-6.6` | ✅ | ✅ | ✅ (+SUSFS) | ✅ | ✅ |
| `a16-api36.0-16k-6.6` (16 KB) | ✅ | ✅ ¹ | ✅ (+SUSFS) ¹ | ✅ | ✅ |
| `a16-api36.1-6.12` | ✅ | ✅ | ✅ (+SUSFS) | ✅ | ✅ |
| `a17-api37.0-6.12` | ✅ | ✅ | ✅ (+SUSFS) | ✅ | ✅ |
| `a17-api37.1-6.12` (16 KB) | ✅ | ✅ ¹ | ✅ (+SUSFS) ¹ | ✅ | ✅ |

✅ = boot, root and manager pass (and SUSFS loads for the preview). ¹ with the 16 KB step:
`avd-ksu.py ksud` after the first boot installs the release's 16 KB aligned ksud, since the
KernelSU-Next manager's own cannot run there (Android also shows its "This app isn't 16 KB
compatible" notice for that manager; root and `su` work regardless). The SUSFS check only covers
loading; partial hiding on A13/A14 is described under
[Preview](#preview-kernelsu-next--susfs-kernelsu-next-susfs).

The `stock` variant boots the unpatched images, as a baseline for the harness. A second job,
[`scripts/check_images.py`](scripts/check_images.py), lists Google's current x86_64 Play Store images
(API 33+), reads each one's kernel string over HTTP range requests and fails when a kernel has no target.

## Adding an AVD kernel

1. Add an entry to `.github/avd-targets.json`: `kernel_release` and `build_id` from
   `python avd-ksu.py list`, `kmi`, and `probe_image` (zip name in Google's
   [sys-img repository](https://dl.google.com/android/repository/sys-img/google_apis_playstore/sys-img2-3.xml));
   the **Boot test** workflow's image check lists the kernels that need one. Copy `patches` from the
   target of the same kernel line.
2. Run **Build AVD LKMs** for that target, release, then run **Boot test** for it. To test on your own
   machine instead, use a dedicated test AVD (boot 1 wipes the AVD's user data):
   `ALLOW_WIPE=1 scripts/boot-test.sh <test-avd> <patched-ramdisk.img> <manager.apk> <package> <out-dir>`.

## Credits

- Forked from [leemikepop/avd-kernelsu-x86_64](https://github.com/leemikepop/avd-kernelsu-x86_64), which
  built the per-AVD KernelSU / KernelSU-Next pipeline and the SUSFS preview; this fork adds FinaSU and
  BakaSU.
- [FinaSU](https://github.com/LyraVoid/FinaSU) by LyraVoid.
- [BakaSU](https://github.com/Baka-SU/BakaSU) by the Baka-SU team.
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
