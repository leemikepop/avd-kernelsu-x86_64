# How it works

## Why per-AVD modules

x86_64 GKI kernels have no KMI stability guarantee, and the LKMs attached to upstream releases are built
from the latest DDK source. On some AVD kernels they fail to load (A14) or trip kCFI and panic (A15).
This repository builds `kernelsu.ko` for each AVD kernel against the **exact** `kernel/common` revision
named in that kernel's Android CI build manifest, with the kernel's own config (read from `kernel-ranchu`,
`CONFIG_IKCONFIG=y`) and the matching DDK clang.

## How patching works

On first use `avd-ksu` downloads the `kernelsu.ko` for your AVD's kernel and the `ksud` / `ksuinit`
binaries for your host (and, for `setup`, the manager APK) from this repository's [Releases](https://github.com/leemikepop/avd-kernelsu-x86_64/releases) (verified against `SHA256SUMS`)
and caches them in `~/.cache/avd-ksu` (override with `AVD_KSU_CACHE`). Without `--version` it uses the
newest stable release of the chosen variant: `kernelsu-vX.Y.Z` or `kernelsu-next-vX.Y.Z` (for the
`kernelsu-next-susfs` preview, which only has prereleases, the newest prerelease).

The SDK's `ramdisk.img` is shared by **every AVD that uses the same system image**. Writing the patched
ramdisk to its own file (`--out`) leaves the SDK untouched, so stock and rooted AVDs can live side by side
and undoing it is just booting without `-ramdisk`. That is why the usage examples use `--out` + `-ramdisk`;
the [in-place mode](command-line.md#alternative-patch-the-sdk-ramdisk-in-place) is the exception.

## 16 KB page images

The 16 KB images (`google_apis_playstore_ps16k`) boot an x86_64 kernel with `page_shift=14`. From
API 36.1 on that is the same binary as the 4 KB image's; API 35 and 36.0 have their own builds, listed
in [Supported AVDs](../README.md#supported-avds).
KernelSU v3.3.1 works on 16 KB images as usual. KernelSU-Next needs one extra setup step there, see
[KernelSU-Next on 16 KB images](command-line.md#kernelsu-next-on-16-kb-images).
