# KernelSU LKM for Android Studio AVDs (x86_64)

Root a **stock** Android Studio emulator image with [KernelSU](https://github.com/tiann/KernelSU) or
[KernelSU-Next](https://github.com/KernelSU-Next/KernelSU-Next) in LKM mode. The kernel is never replaced:
only the system image's `ramdisk.img` is patched to load `kernelsu.ko` at boot.

> Looking for the old approach that rebuilds the whole GKI kernel (`bzImage`), or for arm64 hosts?
> It lives on the [`legacy-gki-build`](../../tree/legacy-gki-build) branch.

## Quick start

You need Android Studio's emulator on a **Windows or Linux** x86_64 PC, and an AVD made from an
**x86_64 Google Play** system image whose kernel is listed under [Supported AVDs](#supported-avds)
(Android 13 to 17). No Python, shell or kernel build is needed.

1. **Download `avd-ksu`** from the [latest release](../../releases/latest):

   | Host | File |
   | :--- | :--- |
   | Windows | [`avd-ksu-windows-x86_64.exe`](https://github.com/leemikepop/avd-kernelsu-x86_64/releases/latest/download/avd-ksu-windows-x86_64.exe) |
   | Linux | [`avd-ksu-linux-x86_64`](https://github.com/leemikepop/avd-kernelsu-x86_64/releases/latest/download/avd-ksu-linux-x86_64), then `chmod +x avd-ksu-linux-x86_64` |

   The program is not code-signed. If Windows says *Windows protected your PC*, choose
   *More info > Run anyway*. The release's `SHA256SUMS` lists its checksum.
2. **Run it.** Double-click the `.exe` (Linux: `./avd-ksu-linux-x86_64`). A console window opens and
   your browser shows the avd-ksu page. Keep the console open while you use the page; closing it quits
   avd-ksu (an emulator it started keeps running).
3. **On the page:**
   1. choose **KernelSU**, **KernelSU Next** or **KernelSU Next + SUSFS (preview)**, and a version
      (*Latest* unless you need an older one);
   2. pick your emulator in the list (*Kernel* says whether there is a build for it, and the emulator must
      be closed);
   3. click **Root the selected emulator**.

avd-ksu then patches a copy of the emulator's ramdisk, starts the emulator, installs the matching
manager app, opens it, and restarts the emulator once. This takes about five minutes: leave the emulator
alone until the page says *Done*. The manager then shows *Working (LKM)*, and apps can request root.
The **Command log** at the bottom of the page lists every command avd-ksu runs for you (`ksud`,
`emulator`, `adb`) with its output, so you can see exactly what it did or repeat a step by hand.

| Root solution | Manager app | Notes |
| :--- | :--- | :--- |
| KernelSU | KernelSU (`me.weishu.kernelsu`) | works on 4 KB and 16 KB page images |
| KernelSU Next | KernelSU Next (`com.rifsxd.ksunext`) | 16 KB page images need *Allow root for adb shell* ([why](#kernelsu-next-on-16-kb-images)) |
| KernelSU Next + SUSFS | the KernelSU Next build attached to the preview release | **preview**, not an upstream release; also installs the SUSFS module ([details](#susfs-preview-details)) |

### Options

- **Allow root for adb shell during setup** (off by default). avd-ksu boots a second, setup-only
  ramdisk in which `adb shell su` works, and uses it to install `ksud` and the SUSFS module itself.
  The last restart always uses the normal ramdisk, so adb shell has no root afterwards (grant *Shell* in
  the manager if you want it). Required for KernelSU Next on 16 KB page images. Without it, the SUSFS
  preview pauses and asks you to install the module in the manager (*Module > + > Downloads >*
  `susfs_guard_lkm_avd-x86_64-….zip`), then press **Continue**; do not reboot from the manager there.
- **Advanced > Patch the SDK ramdisk itself** (off by default). By default the SDK's `ramdisk.img` is
  left alone and avd-ksu keeps the patched copy in its own folder (shown at the bottom of the page). With
  this option the SDK image itself is patched (the original is kept as `ramdisk.img.stock`), so a cold
  boot from Android Studio has root too, but **every AVD that uses the same system image** is affected.

### After setup

Each emulator row has buttons for later:

- **Start** boots the emulator with its patched ramdisk. **Copy start command** gives the same as one
  `emulator …` command line, and `avd-ksu start --avd <name>` does it from a terminal. Started from
  Android Studio's Device Manager, the emulator boots the stock ramdisk: no root, nothing broken (unless
  you patched the SDK ramdisk itself).
- **Restore** removes avd-ksu's patch (or puts the SDK's stock ramdisk back). The manager app and
  everything on the AVD stay.
- **Remove SUSFS** uninstalls the SUSFS module (needs root for adb shell; the manager's module list does
  the same).

Run setup again after updating the system image in SDK Manager (a new image revision can bring a new
kernel) or to move to a newer release.

### If something goes wrong

| Message | What to do |
| :--- | :--- |
| *No build for this kernel* | The AVD's image is not in [Supported AVDs](#supported-avds) (a different image type or revision). Use an x86_64 Google Play image at its latest revision. |
| *Close this emulator first* | Close the emulator window, then click **Refresh**. |
| *16 KB page images need "Allow root for adb shell"* | Tick that option (KernelSU Next on `_ps16k` images). |
| *Cannot reach GitHub* | avd-ksu downloads the release files from GitHub (then caches them). Without a token GitHub allows 60 requests an hour; set `GITHUB_TOKEN` if you hit that limit. |
| *Failed: …* | The **Command log** at the bottom of the page shows each command and what it printed; the last ones show what went wrong. The emulator's own output is in the `logs` folder next to the patched ramdisks. avd-ksu stops the emulator cleanly; running setup again is safe and never wipes the AVD. |

Tips: for Android 16 QPR (API 36.1) with LSPosed or Zygisk, give the AVD at least 4096 MB of RAM. If a
reboot from the manager ever hangs, close the emulator and use **Start** instead.

## Command line

Everything on the page is also a command, and the steps below show how to do it by hand:

```text
avd-ksu                     open the page (same as avd-ksu gui; --no-browser only prints its address)
avd-ksu setup   --avd <name> [--variant V] [--version V] [--allow-shell] [--in-place]
avd-ksu start   --avd <name>
avd-ksu list                AVDs, kernels, whether they are supported
avd-ksu patch   --avd <name> [--variant V] [--version V] [--out FILE] [--allow-shell]
avd-ksu restore --avd <name>
avd-ksu status  --avd <name>
avd-ksu susfs   [--serial emulator-5554] [--version V] [--push | --remove]
avd-ksu ksud    [--serial emulator-5554] [--variant V] [--version V]
```

`V` for `--variant` is `kernelsu` (default), `kernelsu-next` or `kernelsu-next-susfs`; without
`--version` the newest release is used. `avd-ksu <command> -h` lists a command's options.

### Step by step

Pick the one section that matches your case; each has every step in order.

| Case | Section |
| :--- | :--- |
| KernelSU (4 KB and 16 KB images) | [KernelSU](#kernelsu) |
| KernelSU-Next on a 4 KB image | [KernelSU-Next](#kernelsu-next) |
| KernelSU-Next on a 16 KB image | [KernelSU-Next on 16 KB images](#kernelsu-next-on-16-kb-images) |
| KernelSU-Next + SUSFS (preview), 4 KB or 16 KB image | [Preview: KernelSU-Next + SUSFS](#preview-kernelsu-next--susfs-kernelsu-next-susfs) |
| Root the SDK image itself, also when started from Android Studio | [Alternative: patch the SDK ramdisk in place](#alternative-patch-the-sdk-ramdisk-in-place) |

16 KB images are the `google_apis_playstore_ps16k` system images (API 35, 36.0, 37.1, 37.2); all others
are 4 KB images. `patch` with a KernelSU-Next variant prints a note when it detects a 16 KB image.

All sections except the last write the patched ramdisk to its own file (`--out`) and boot it with
`-ramdisk`, which leaves the SDK's `ramdisk.img` untouched (see [How patching works](#how-patching-works)).
The examples use one AVD per API level named `API<level>-GAPPS` (e.g. `API33-GAPPS`, `API36.0-GAPPS`,
`API36.1-GAPPS`; keep `.0`/`.1` because 36.0 and 36.1 use different kernels). Use your AVD's name from
`avd-ksu list`. The manager APKs are attached to each release.

Every section ends the setup with one restart: the manager installs `/data/adb/ksud` when you first open
it, and ksud's boot stages (modules, `post-fs-data` scripts) only run on the next boot. Reboot from the
manager (power icon > Reboot) or close the emulator and start it again with the same command; both keep
the `-ramdisk`. If an in-guest reboot ever hangs, use the second way. Soft reboot is not enough.

### KernelSU

```sh
# AVDs, kernels, ramdisk state
avd-ksu list
avd-ksu patch --avd API35-GAPPS --out ksu-API35.img
emulator -avd API35-GAPPS -ramdisk ksu-API35.img -no-snapshot-load
# install and open the KernelSU manager APK of the same version, then restart once
# (manager > Reboot, or close the emulator and run the emulator command again)
```

The manager shows *Working (LKM)*; apps can request root. Without `--version`, `patch` uses the newest
KernelSU release; add e.g. `--version v3.3.1` to pin one. Use the manager APK of that same upstream
version: the release attaches it, unmodified from [KernelSU releases](https://github.com/tiann/KernelSU/releases). `-no-snapshot-load` makes it a
cold boot: a Quick Boot snapshot would restore the old state. KernelSU v3.3.1 works on 16 KB images with
the same steps.

### KernelSU-Next

```sh
# AVDs, kernels, ramdisk state
avd-ksu list
avd-ksu patch --avd API35-GAPPS --variant kernelsu-next --version v3.4.2 --out ksun-API35.img
emulator -avd API35-GAPPS -ramdisk ksun-API35.img -no-snapshot-load
# install and open the KernelSU-Next manager APK v3.4.2, then restart once
# (manager > Reboot, or close the emulator and run the emulator command again)
```

The manager shows *Working (LKM)*; apps can request root. The manager APK must be the same upstream version
as `--version`: the release attaches it, unmodified from [KernelSU-Next releases](https://github.com/KernelSU-Next/KernelSU-Next/releases). On a
16 KB image, use the next section instead.

### KernelSU-Next on 16 KB images

KernelSU-Next's manager APK ships `libksud.so` (the binary it installs as `/data/adb/ksud`) with 4 KB
aligned LOAD segments, which cannot run on a 16 KB image. Without `/data/adb/ksud` there is no `su`, no
boot stages, and the manager cannot get root itself, so it cannot grant root to anything either. The
releases therefore attach a 16 KB aligned build, `ksud-<variant>-<version>-x86_64-linux-android`, and
`avd-ksu ksud` installs it from adb shell. That one step needs root for adb shell, i.e. a ramdisk
patched with `--allow-shell` (`avd-ksu setup --allow-shell`, or the page with *Allow root for adb shell*,
does all of the following by itself):

```sh
avd-ksu patch --avd API37.1-GAPPS --variant kernelsu-next --allow-shell --out ksun-shell.img
avd-ksu patch --avd API37.1-GAPPS --variant kernelsu-next --out ksun.img
emulator -avd API37.1-GAPPS -ramdisk ksun-shell.img -no-snapshot-load
# install and open the KernelSU-Next manager APK of the same version, then
# install /data/adb/ksud (same --version as the patch):
avd-ksu ksud --variant kernelsu-next
# close the emulator, then from now on:
emulator -avd API37.1-GAPPS -ramdisk ksun.img -no-snapshot-load
```

After that, the manager works (Superuser page), apps can request root, and adb shell has no root again
(`ksud` stays installed in `/data`). Keep using `ksun-shell.img` instead if you want `adb shell su`. The
manager APK warns that it is not 16 KB compatible and runs in the page size compatibility mode. Its
module page still uses its own `libksud.so`, so it cannot install or list modules on a 16 KB image.

### Preview: KernelSU-Next + SUSFS (`kernelsu-next-susfs`)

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

On a 16 KB image the manager cannot install or list modules (see the previous section), so do the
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
[SUSFS preview details](#susfs-preview-details).

### Alternative: patch the SDK ramdisk in place

Without `--out`, `patch` replaces the SDK `ramdisk.img` (original kept as `ramdisk.img.stock`), so the AVD
is rooted even when started from Android Studio, and so is every other AVD on that image.

```sh
# any --variant / --version / --allow-shell as above
avd-ksu patch --avd API35-GAPPS
# cold boot (Device Manager > Cold Boot Now, or emulator -no-snapshot-load), install and open the
# manager APK, then restart once (manager > Reboot, or cold-boot again)
# kernel and ramdisk state of the AVD's image:
avd-ksu status --avd API35-GAPPS
# put the stock ramdisk back, then cold boot:
avd-ksu restore --avd API35-GAPPS
```

A ramdisk already patched by rootAVD/Magisk is detected through its `ramdisk.img.backup`, which is used as
the stock source. For KernelSU-Next on a 16 KB image, the `ksud` step works the same way: patch with
`--allow-shell`, run `ksud`, then patch again without `--allow-shell`.

### Tips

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
(`google_apis`, `default`, `*_ps16k`, `-extNN`) may ship a different kernel; `avd-ksu list` shows yours
and `patch` refuses kernels that are not in the table. Minimum upstream versions: **KernelSU v3.3.0**, **KernelSU-Next v3.4.0**.

## Why per-AVD modules

x86_64 GKI kernels have no KMI stability guarantee, and the LKMs attached to upstream releases are built
from the latest DDK source. On some AVD kernels they fail to load (A14) or trip kCFI and panic (A15).
This repository builds `kernelsu.ko` for each AVD kernel against the **exact** `kernel/common` revision
named in that kernel's Android CI build manifest, with the kernel's own config (read from `kernel-ranchu`,
`CONFIG_IKCONFIG=y`) and the matching DDK clang.

## How patching works

On first use `avd-ksu` downloads the `kernelsu.ko` for your AVD's kernel and the `ksud` / `ksuinit`
binaries for your host (and, for `setup`, the manager APK) from this repository's [Releases](../../releases) (verified against `SHA256SUMS`)
and caches them in `~/.cache/avd-ksu` (override with `AVD_KSU_CACHE`). Without `--version` it uses the
newest stable release of the chosen variant: `kernelsu-vX.Y.Z` or `kernelsu-next-vX.Y.Z` (for the
`kernelsu-next-susfs` preview, which only has prereleases, the newest prerelease).

The SDK's `ramdisk.img` is shared by **every AVD that uses the same system image**. Writing the patched
ramdisk to its own file (`--out`) leaves the SDK untouched, so stock and rooted AVDs can live side by side
and undoing it is just booting without `-ramdisk`. That is why the usage examples use `--out` + `-ramdisk`;
the [in-place mode](#alternative-patch-the-sdk-ramdisk-in-place) is the exception.

## SUSFS preview details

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
[`third_party/ksu_susfs`](third_party/ksu_susfs) (GPL-3.0), pinned to the commit that matches this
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
- For tools that manage rules (front-ends, scripts): [`docs/susfs-interface.md`](docs/susfs-interface.md)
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
| 16 KB images (API 35, 36.0, 37.1, 37.2) | works after the one-time `avd-ksu ksud --variant kernelsu-next-susfs` step of [KernelSU-Next on 16 KB images](#kernelsu-next-on-16-kb-images) (tested on API 36.0 and 37.1 16 KB: root, `susfs` install, autoload with a ramdisk without `--allow-shell`). Install SUSFS with `avd-ksu susfs` from the `--allow-shell` ramdisk: the manager's module page fails there (install error 139, empty module list) |

## Releases

Each release corresponds to one upstream version and is tagged `<variant>-<version>`, e.g.
`kernelsu-v3.3.1`, `kernelsu-next-v3.4.2`. Assets:

| Asset | Content |
| :--- | :--- |
| `<target>_<variant>-<version>_kernelsu.ko` | LKM for one AVD kernel |
| `<target>_kernelsu-next-susfs-<version>_susfs_guard_lkm.ko` | SUSFS guard LKM (`kernelsu-next-susfs` only) |
| `susfs_guard_lkm_avd-x86_64-<version>.zip` | the same LKMs as a KernelSU module that loads the matching one at boot, plus the x86_64 `ksu_susfs` tool (`kernelsu-next-susfs` only) |
| `KernelSU_*.apk`, `KernelSU_Next_*.apk` | the manager: the upstream release's own APK (for the preview, the official upstream CI build) |
| `ksud-<variant>-<version>-<triple>[.exe]` | host `ksud` (Windows, Linux, macOS) used for `boot-patch` |
| `ksuinit-x86_64-<variant>-<version>` | `ksuinit` placed into the ramdisk as `/init` |
| `avd-ksu-windows-x86_64.exe`, `avd-ksu-linux-x86_64` | the patch tool with its graphical interface ([source](cmd/avd-ksu)) |
| `avd-targets.json`, `SHA256SUMS` | target list, checksums |

KernelSU host tools come from the upstream release; KernelSU-Next does not publish host `ksud`
or `ksuinit-x86_64`, so they are built here from the same tag.

`avd-ksu` itself is the Go program in [`cmd/avd-ksu`](cmd/avd-ksu) and [`internal/`](internal); build it with
`go build ./cmd/avd-ksu` (Go 1.23+, no cgo, so `GOOS=windows` or `GOOS=linux` builds either host from anywhere).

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
  [tiann/KernelSU#3966](https://github.com/tiann/KernelSU/pull/3966), released in KernelSU v3.3.2,
  skipped there; KernelSU-Next has no release with it yet): the `do_syscall_64` replacement re-read
  the syscall number even when seccomp had denied the syscall, so the syscall ran anyway. This affects
  upstream v3.3.0 and v3.3.1 on kernels < 5.16.
- `x86_64-do_syscall_64-fallback.patch` / `x86_64-do_syscall_64-fallback-ksun.patch` (A14 only; merged
  upstream as [tiann/KernelSU#3963](https://github.com/tiann/KernelSU/pull/3963), released in KernelSU
  v3.3.2, skipped there; KernelSU-Next has no release with it yet): the 6.1.23 AVD kernel has neither
  `x64_sys_call` nor commit fb13b11d, but upstream only falls back to replacing `do_syscall_64` on
  kernels < 5.16, so the module loads but its syscall hooks never fire. The two files are the upstream
  commits themselves (tiann `02ffbd44`, KernelSU-Next `2d391b91`, which differ in one
  `CONFIG_X86_X32_ABI` condition), so each is skipped automatically once a release contains it.
- `x86_64-kcfi-icall-trampoline.patch` / `x86_64-kcfi-icall-trampoline-ksun.patch` (A15, A16, A17;
  proposed upstream as [tiann/KernelSU#4061](https://github.com/tiann/KernelSU/pull/4061)): on 6.2+
  x86_64 kernels `module_finalize()` rewrites the four bytes after a `41 ba` / `eb 0c` found 14 bytes
  in front of any indirect call, taking it for the kCFI caller sequence. In front of a `__nocfi` call
  those bytes are arbitrary, and in six places they come from a relocation, so they depend on where
  the module was loaded: in `ksu_hook_execve_common()` an unlucky load (estimated at most 1 in 32768)
  would corrupt the code before the call to the original `execve`. The patch routes every unchecked
  call through one `noinline __nocfi` trampoline, `ksu_icall8()`, whose call has fixed bytes in front
  of it. The two files carry the same change for KernelSU v3.3.2 and KernelSU-Next v3.4.2, whose
  surrounding code differs.

## Adding an AVD kernel

`python scripts/check_images.py` reads the kernel release of every current x86_64 Play Store image
(API 33 and later) from Google's sys-img repository, fetching only each zip's `kernel-ranchu`, and lists
the ones no target covers.

1. Add an entry to `.github/avd-targets.json`: `kernel_release` and `build_id` from
   `avd-ksu list`, `kmi`, and `probe_image` (zip name in Google's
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

- This repository (scripts, workflows, `avd-ksu`, docs) is [Apache-2.0](LICENSE).
- [`patches/`](patches/) modify KernelSU's `kernel/` directory and are
  [GPL-2.0-only](patches/LICENSE), like the code they change.
- Release assets keep their upstream licenses: `*_kernelsu.ko` is GPL-2.0-only, and `ksud` /
  `ksuinit` are GPL-3.0-or-later. Each release's notes link the exact upstream commit, patches,
  `kernel/common` commit and build scripts used to build it.
