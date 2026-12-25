# KernelSU for Android Studio emulators (x86_64)

Root a stock Android Studio emulator with [KernelSU](https://github.com/tiann/KernelSU),
[KernelSU Next](https://github.com/KernelSU-Next/KernelSU-Next) or KernelSU Next + SUSFS (preview), without
replacing its kernel. **avd-ksu** does it from a page in your browser or from the command line.

## Download

**[Windows](https://github.com/leemikepop/avd-kernelsu-x86_64/releases/latest/download/avd-ksu-windows-x86_64.exe)** ·
**[Linux](https://github.com/leemikepop/avd-kernelsu-x86_64/releases/latest/download/avd-ksu-linux-x86_64)** (then `chmod +x`)

This one file **is** avd-ksu, both the page and the command line (CLI); there is no separate CLI download. Run it
without arguments for the page, or with a command in a terminal. It finds new KernelSU versions by itself. It is not
code-signed: if Windows shows a warning, choose *More info > Run anyway*.

## Use the page

1. Run avd-ksu. Its page opens in your browser.
2. Pick your emulator, or create a new one there.
3. Click **Root**. It takes about 5 minutes.

Afterwards, start the emulator from avd-ksu: started from Android Studio it boots without root.

## Use the command line

`avd-ksu` below is the file you downloaded: rename it to `avd-ksu` (Windows: `avd-ksu.exe`), or type its full name.
In its folder, start it with `./avd-ksu` (PowerShell: `.\avd-ksu`).

```sh
avd-ksu list                                  # your emulators, and whether they are supported
avd-ksu setup --avd NAME                      # root with KernelSU
avd-ksu setup --avd NAME --variant ksun         # KernelSU Next
avd-ksu setup --avd NAME --variant ksun-susfs --allow-shell
avd-ksu start --avd NAME                      # start it with root later
```

On a 16 KB image, `ksun` needs `--allow-shell` too. [All commands](docs/command-line.md)

## Supported AVDs

Use a **Google Play x86_64** system image at its latest revision.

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

Other images can have a different kernel; `avd-ksu list` shows yours. A build for a kernel that is not in the
table is refused.

## More

- [Troubleshooting](docs/troubleshooting.md)
- [Command line, step by step](docs/command-line.md)
- [KernelSU Next + SUSFS](docs/susfs.md), and its [interfaces for front-ends](docs/susfs-interface.md)
- [How it works](docs/how-it-works.md)
- [Builds, releases, workflows and patches](docs/building.md)
- Rebuilding the whole GKI kernel (the old approach) and arm64 hosts:
  [`legacy-gki-build`](../../tree/legacy-gki-build) branch

## Credits and license

Thanks to [5ec1cff](https://5ec1cff.github.io/my-blog/2024/01/16/avd-ksu/) (also for the x86_64 LKM work in KernelSU
[#3562](https://github.com/tiann/KernelSU/pull/3562) / [#3570](https://github.com/tiann/KernelSU/pull/3570)),
[nzaar9/avd-kernelsu](https://github.com/nzaar9/avd-kernelsu) and [Ylarod](https://github.com/Ylarod) (DDK images).

[Apache-2.0](LICENSE); [`patches/`](patches/) are [GPL-2.0-only](patches/LICENSE), and release files keep their
upstream licenses ([details](docs/building.md#licenses)).
