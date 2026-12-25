# Builds and releases

## Releases

avd-ksu is released on its own as `avd-ksu-vX.Y.Z`, always marked *Latest*. The KernelSU builds it
downloads are separate releases, one per upstream version, tagged `<variant>-<version>`, e.g.
`kernelsu-v3.3.2` or `kernelsu-next-v3.4.2`. Their files use short names: `ksu` (KernelSU), `ksun`
(KernelSU Next) and `ksun-sus` (KernelSU Next + SUSFS). Releases up to 2026-12 have the full variant name
there; avd-ksu reads both.

| Asset | Content |
| :--- | :--- |
| `<target>_<name>-<version>_kernelsu.ko` | LKM for one AVD kernel |
| `<target>_ksun-sus-<version>_susfs_guard_lkm.ko` | SUSFS guard LKM (`ksun-sus` only) |
| `susfs_guard_lkm_avd-x86_64-<version>.zip` | the same LKMs as a KernelSU module that loads the matching one at boot, plus the x86_64 `ksu_susfs` tool (`ksun-sus` only) |
| `KernelSU_*.apk`, `KernelSU_Next_*.apk` | the manager: the upstream release's own APK (for the preview, the official upstream CI build) |
| `ksud-<name>-<version>-<triple>[.exe]` | host `ksud` (Windows, Linux, macOS) used for `boot-patch` |
| `ksuinit-x86_64-<name>-<version>` | `ksuinit` placed into the ramdisk as `/init` |
| `avd-targets.json`, `SHA256SUMS` | target list, checksums |

KernelSU host tools come from the upstream release; KernelSU-Next does not publish host `ksud`
or `ksuinit-x86_64`, so they are built here from the same tag.

`avd-ksu` itself is the Go program in [`cmd/avd-ksu`](../cmd/avd-ksu) and [`internal/`](../internal); build it with
`go build ./cmd/avd-ksu` (Go 1.23+, no cgo, so `GOOS=windows` or `GOOS=linux` builds either host from anywhere).

Minimum upstream versions: **KernelSU v3.3.0**, **KernelSU-Next v3.4.0**.

## Workflows

- **Build AVD LKMs** (`build-lkm.yml`): any upstream tag, branch or commit → artifacts.
- **Release AVD LKMs** (`release-lkm.yml`): an upstream `vX.Y.Z` tag → GitHub Release.
- **Release avd-ksu** (`release-tool.yml`): the tool itself → GitHub Release, marked *Latest*.

Per target, CI:

1. reads `kernel-ranchu` straight out of the Google system image zip with HTTP range requests and checks
   its version string against `.github/avd-targets.json`;
2. takes the `kernel/common` revision from `ci.android.com` manifest of that Build ID and downloads that
   revision as a tarball;
3. builds in `ghcr.io/ylarod/ddk-min:<kmi>` with the kernel's own config
   ([`scripts/build-lkm.sh`](../scripts/build-lkm.sh)), keeping `CONFIG_RUST=y` code generation even though
   the image has no `rustc` (it changes kCFI hashing and function entry padding);
4. applies the target's patches from [`patches/`](../patches/) and fails if the config drifts from the device;
5. checks the module with [`scripts/x86_icall_windows.py`](../scripts/x86_icall_windows.py): on 6.2+
   kernels no indirect call may have bytes in front of it that the kernel could take for a kCFI
   sequence and rewrite at load time (see `x86_64-kcfi-icall-trampoline.patch` below).

Local build (Docker): `scripts/build-target.sh <target> <kernelsu|kernelsu-next> <upstream-repo> <ref> <work-dir>`.

## Patches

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

## Licenses

- This repository (scripts, workflows, `avd-ksu`, docs) is [Apache-2.0](../LICENSE).
- [`patches/`](../patches/) modify KernelSU's `kernel/` directory and are
  [GPL-2.0-only](../patches/LICENSE), like the code they change.
- Release assets keep their upstream licenses: `*_kernelsu.ko` is GPL-2.0-only, and `ksud` /
  `ksuinit` are GPL-3.0-or-later. Each release's notes link the exact upstream commit, patches,
  `kernel/common` commit and build scripts used to build it.
