# Command line

`avd-ksu` is the file from the [download links](../README.md#download), `avd-ksu-windows-x86_64.exe` or
`avd-ksu-linux-x86_64`: the page and the command line are the same program.

Everything on the page except creating an emulator is also a command, and the steps below show how to do it by hand:

```text
avd-ksu                     open the page (same as avd-ksu gui; --no-browser only prints its address)
avd-ksu setup   --avd <name> [--variant V] [--version V] [--allow-shell] [--in-place] [--wipe]
avd-ksu start   --avd <name>
avd-ksu list                AVDs, kernels, whether they are supported
avd-ksu patch   --avd <name> [--variant V] [--version V] [--out FILE] [--allow-shell]
avd-ksu restore --avd <name>
avd-ksu status  --avd <name>
avd-ksu susfs   [--serial emulator-5554] [--version V] [--push | --remove]
avd-ksu ksud    [--serial emulator-5554] [--variant V] [--version V]
```

`V` for `--variant` is `ksu` (KernelSU, the default), `ksun` (KernelSU Next) or `ksun-susfs` (KernelSU Next +
SUSFS); the full names `kernelsu`, `kernelsu-next` and `kernelsu-next-susfs` work too. Without `--version` the
newest release is used. `avd-ksu <command> -h` lists a command's options.

## Step by step

Pick the one section that matches your case; each has every step in order.

| Case | Section |
| :--- | :--- |
| KernelSU (4 KB and 16 KB images) | [KernelSU](#kernelsu) |
| KernelSU-Next on a 4 KB image | [KernelSU-Next](#kernelsu-next) |
| KernelSU-Next on a 16 KB image | [KernelSU-Next on 16 KB images](#kernelsu-next-on-16-kb-images) |
| KernelSU-Next + SUSFS (preview), 4 KB or 16 KB image | [Preview: KernelSU-Next + SUSFS](susfs.md) |
| Root the SDK image itself, also when started from Android Studio | [Alternative: patch the SDK ramdisk in place](#alternative-patch-the-sdk-ramdisk-in-place) |

16 KB images are the `google_apis_playstore_ps16k` system images (API 35, 36.0, 37.1, 37.2); all others
are 4 KB images. `patch` with a KernelSU-Next variant prints a note when it detects a 16 KB image.

All sections except the last write the patched ramdisk to its own file (`--out`) and boot it with
`-ramdisk`, which leaves the SDK's `ramdisk.img` untouched (see [How patching works](how-it-works.md#how-patching-works)).
The examples use one AVD per API level named `API<level>-GAPPS` (e.g. `API33-GAPPS`, `API36.0-GAPPS`,
`API36.1-GAPPS`; keep `.0`/`.1` because 36.0 and 36.1 use different kernels). Use your AVD's name from
`avd-ksu list`. The manager APKs are attached to each release.

Every section ends the setup with one restart: the manager installs `/data/adb/ksud` when you first open
it, and ksud's boot stages (modules, `post-fs-data` scripts) only run on the next boot. Reboot from the
manager (power icon > Reboot) or close the emulator and start it again with the same command; both keep
the `-ramdisk`. If an in-guest reboot ever hangs, use the second way. Soft reboot is not enough.

## KernelSU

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

## KernelSU-Next

```sh
# AVDs, kernels, ramdisk state
avd-ksu list
avd-ksu patch --avd API35-GAPPS --variant ksun --version v3.4.2 --out ksun-API35.img
emulator -avd API35-GAPPS -ramdisk ksun-API35.img -no-snapshot-load
# install and open the KernelSU-Next manager APK v3.4.2, then restart once
# (manager > Reboot, or close the emulator and run the emulator command again)
```

The manager shows *Working (LKM)*; apps can request root. The manager APK must be the same upstream version
as `--version`: the release attaches it, unmodified from [KernelSU-Next releases](https://github.com/KernelSU-Next/KernelSU-Next/releases). On a
16 KB image, use the next section instead.

## KernelSU-Next on 16 KB images

KernelSU-Next's manager APK ships `libksud.so` (the binary it installs as `/data/adb/ksud`) with 4 KB
aligned LOAD segments, which cannot run on a 16 KB image. Without `/data/adb/ksud` there is no `su`, no
boot stages, and the manager cannot get root itself, so it cannot grant root to anything either. The
releases therefore attach a 16 KB aligned build, `ksud-ksun-<version>-x86_64-linux-android`, and
`avd-ksu ksud` installs it from adb shell. That one step needs root for adb shell, i.e. a ramdisk
patched with `--allow-shell` (the page, or `avd-ksu setup --allow-shell`, does all of the following by
itself):

```sh
avd-ksu patch --avd API37.1-GAPPS --variant ksun --allow-shell --out ksun-shell.img
avd-ksu patch --avd API37.1-GAPPS --variant ksun --out ksun.img
emulator -avd API37.1-GAPPS -ramdisk ksun-shell.img -no-snapshot-load
# install and open the KernelSU-Next manager APK of the same version, then
# install /data/adb/ksud (same --version as the patch):
avd-ksu ksud --variant ksun
# close the emulator, then from now on:
emulator -avd API37.1-GAPPS -ramdisk ksun.img -no-snapshot-load
```

After that, the manager works (Superuser page), apps can request root, and adb shell has no root again
(`ksud` stays installed in `/data`). Keep using `ksun-shell.img` instead if you want `adb shell su`. The
manager APK warns that it is not 16 KB compatible and runs in the page size compatibility mode. Its
module page still uses its own `libksud.so`, so it cannot install or list modules on a 16 KB image.

## Alternative: patch the SDK ramdisk in place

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

## Tips

- Always start the rooted AVD from the command line with `-ramdisk`; starting it from Android Studio's
  Device Manager boots the stock ramdisk (no root, nothing broken).
- `adb shell su` is denied until you grant the Shell app in the manager. Add `--allow-shell` when
  patching to allow it from the start (convenient for testing; KernelSU-Next on 16 KB images needs it
  once, see above).
- Re-run `patch` after updating the system image in SDK Manager: a new image revision can come with a
  new kernel, and `patch` refuses kernels it has no module for.
- For Android 16 API 36.1 with LSPosed/Zygisk, give the AVD at least 4096 MB RAM.
