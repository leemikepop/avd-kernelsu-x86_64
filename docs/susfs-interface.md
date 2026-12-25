# SUSFS interfaces for front-ends

What the `kernelsu-next-susfs` preview offers to tools that manage SUSFS rules (a WebUI module, a
script, an app). This repository ships SUSFS and its command-line tool; front-ends live elsewhere and
build on the interfaces below. Everything here needs root (uid 0, e.g. `su -c` or a KernelSU WebUI's
`ksu.exec`): to other processes the `/proc` nodes and `/sys/module/susfs_guard_lkm` do not exist
(`ENOENT`).

Checked against the preview `v3.4.2-110-g2eed7e95` (SUSFS v2.3.0) on API 36.0, 2026-12-06; boot hooks
from the first preview release after that.

## Pieces and where they are

| What | Where |
| :--- | :--- |
| KernelSU module | id `susfs_guard_lkm_avd`, `/data/adb/modules/susfs_guard_lkm_avd/` |
| Load log of this boot | `/data/adb/modules/susfs_guard_lkm_avd/load.log` |
| Load result (the module card) | `description=` in that directory's `module.prop` |
| Kernel module | `susfs_guard_lkm`; loaded when `/sys/module/susfs_guard_lkm` exists |
| Its parameters (root only) | `/sys/module/susfs_guard_lkm/parameters/` |
| Command-line tool | `/data/adb/ksu/bin/ksu_susfs` (on root's `PATH` in KernelSU shells) |
| Boot hooks (see below) | `/data/adb/susfs_guard_lkm_avd/boot.d/*.sh` |

`module.prop`'s description starts with `✅` when SUSFS loaded (`✅ SUSFS v2.3.0 loaded (<ko>, <stage>)`)
and with `❌` when it did not (no build for this kernel, or `ksud insmod` failed). Before the first
load after an install it reads `Not loaded yet. …`. A front-end should treat it as text to show, not
parse more than the first character.

Is SUSFS up: `/sys/module/susfs_guard_lkm` exists. Which version: `ksu_susfs show version` prints
`v2.3.0`; `ksu_susfs show enabled_features` lists the compiled-in features (`CONFIG_KSU_SUSFS_*`).

## Adding rules and changing settings: `ksu_susfs`

Use the CLI for every add and set: it is upstream's own tool (`third_party/ksu_susfs`, simonpunk/susfs4ksu
`6937dd3a`), so its arguments and checks match what users find in SUSFS guides. Commands of SUSFS
v2.3.0:

| Command | Effect | Undo without a reboot |
| :--- | :--- | :--- |
| `add_sus_path <path>` | hide an existing path from app processes KernelSU unmounts (uid ≥ 10000) | `del` in `/proc/susfs_path` |
| `add_sus_path_loop <path>` | like `add_sus_path`, and also re-applied when zygote spawns an app; the path need not exist yet | `del` in `/proc/susfs_path` |
| `add_sus_map <path>` | hide a mapped file from `/proc/self/maps` and related files of those apps | `del` in `/proc/susfs_map` |
| `add_sus_kstat_statically <path> <ino> <dev> <nlink> <size> <atime> <atime_nsec> <mtime> <mtime_nsec> <ctime> <ctime_nsec> <blocks> <blksize>` | fixed `stat` values for a path (`default` keeps a field) | `del` in `/proc/susfs_kstat` |
| `add_sus_kstat <path>`, then `update_sus_kstat <path>` or `update_sus_kstat_full_clone <path>` | record a path's `stat` before it is bind-mounted or overlaid, then finish after the mount | `del` in `/proc/susfs_kstat` |
| `add_open_redirect <target> <redirected> <uid_scheme>` | open `<redirected>` when a matching process opens `<target>` (both must exist) | `del` in `/proc/susfs_open_redirect` |
| `hide_sus_mnts_for_non_su_procs <0\|1>` | hide KernelSU's mounts from non-su processes | run it again with `0` |
| `set_uname <release> <version>` | spoof `uname -r` / `uname -v` for every process (`default` = the real value) | `set_uname default default` |
| `set_cmdline_or_bootconfig <file>` | spoof `/proc/bootconfig` (GKI) with the file's text | **none**: only another file; gone after a reboot |
| `enable_log <0\|1>` | SUSFS kernel log | run it again |
| `enable_avc_log_spoofing <0\|1>` | show `su` as `priv_app` in AVC denials | run it again |
| `show version\|enabled_features\|variant` | read-only | - |

- Exit status is 0 on success. A failure returns the kernel's negative errno as the exit byte (e.g.
  `-EINVAL` → 234, `-ENOENT` → 254); an unknown command prints the usage and exits 234.
- Paths are at most 255 bytes.
- Every rule is gone after a reboot: whatever should last must be applied again at each boot (see
  Boot hooks).
- Not in this version: v2.4.0's `set_priority_uid_filter` and `set_sus_path_uid_filter`.

## Reading and removing rules: `/proc/susfs_*`

These nodes are this LKM's own (upstream SUSFS has no way to list or remove rules). They list every
rule in the kernel, whoever added it (the CLI, another module, a script), so a front-end can show what
is really active. Use them to **read** and to **remove**; add through `ksu_susfs` (see above). Write one
command per `write()`, e.g. `echo "del /data/local/tmp/x" > /proc/susfs_path`; a failed command makes
the write fail (`echo` returns non-zero).

Only the lines described below are a stable format. Every other line in these files (counters,
hook addresses, `stat nr …`, `hooks: …`) is diagnostics and may change between builds: skip lines that
do not match.

### `/proc/susfs_path`: hidden paths (`add_sus_path`, `add_sus_path_loop`)

One line per rule:

```
path=/data/local/tmp/sd1  dev=266338359 ino=66051 name=sd1
path=/proc/susfs_path  dev=20 ino=4026532987 name=susfs_path  [ours: clear/del refuse it]
```

- Rules ending in `[ours: …]` protect SUSFS's own files. They cannot be removed; show them as
  built-in or hide them.
- The listing does not say whether a rule came from `add_sus_path` or `add_sus_path_loop`.
- Write `del <path>` to remove a rule, `clear` to remove all removable ones. (`add <path>` exists too,
  but only for paths that exist now; prefer the CLI.)

### `/proc/susfs_map`: hidden mappings (`add_sus_map`)

```
rules: 1/64
ino=21 dev=7340224
```

- The listing has no path, only the file's inode and the kernel's device number
  (`major << 20 | minor`). To match a saved rule, `stat` its path: `stat -c '%i %t %T' <path>` gives
  the inode and the major and minor in hex.
- Write `del <path>` (the path is resolved again) or `clear`.
- A rule whose path is unknown (added by someone else) or whose file is gone can only be removed with
  `clear`, which removes all of them: there is no `del` by inode and device.

### `/proc/susfs_kstat`: spoofed `stat` (`add_sus_kstat*`)

```
/data/local/tmp/kf ino=66131 dev=65079 flags=0x8 [ino=66131 dev=65079 nlink=1 size=42 atime=… mtime=… ctime=… blocks=8 blksize=4096]
```

- One line per rule, starting with the path; `(empty)` when there are none. The bracket holds the
  values `stat` reports for it.
- Write `del <path>` or `clear`.
- On A13 (API 33) and A14 (API 34) this layer is off: rules are accepted but have no effect.

### `/proc/susfs_open_redirect`: redirects (`add_open_redirect`)

```
/data/local/tmp/or_t -> /data/local/tmp/or_r uid=3 (ino=… dev=… mnt=… | rev: ino=… dev=…)
```

- `uid=` is the rule's `uid_scheme`. `(empty)` when there are none.
- Write `del <target>` or `clear`.

### Settings

| Setting | Read | Change |
| :--- | :--- | :--- |
| SUSFS log | `/proc/susfs_enable_log`: `0` or `1` | `ksu_susfs enable_log <0\|1>` (or write `0`/`1` to the node) |
| AVC log spoofing | `/proc/susfs_avc_spoof`: first field `0` or `1` | `ksu_susfs enable_avc_log_spoofing <0\|1>` (or write `0`/`1`) |
| Hide KernelSU mounts | `/sys/module/susfs_guard_lkm/parameters/mount_stat`, first line, field `hide=0\|1` | `ksu_susfs hide_sus_mnts_for_non_su_procs <0\|1>` |
| uname | `uname -r`, `uname -v` (already spoofed if a rule is active) | `ksu_susfs set_uname …` |
| bootconfig | `/proc/bootconfig` (already spoofed if a rule is active) | `ksu_susfs set_cmdline_or_bootconfig <file>` |

### More of the LKM's own controls

Not reachable through `ksu_susfs`; a front-end may offer them as advanced settings.

- `/proc/susfs_hide_mounts`: path prefixes whose mounts are hidden (default `/data/adb/`). The
  `prefixes:` line lists them; write `add <prefix>`, `del <prefix>`, `set <prefix>` (replace all),
  `clear`, `reset` (back to the default).
- `/proc/susfs_hide_modules`: kernel module names hidden from `/proc/modules`, `/sys/module` and
  kallsyms (default `susfs_guard_lkm`). The `names:` line lists them; write `add <name>`, `del <name>`,
  `set <name>`, `clear`.

## Boot hooks

SUSFS rules must be applied after the LKM is loaded, at every boot. `load.sh` runs the hooks right
after that, so a front-end does not have to wait or retry:

- After SUSFS is up in this boot (loaded by `load.sh` at post-fs-data or service, or already loaded by
  something else at post-fs-data), `load.sh` runs every `/data/adb/susfs_guard_lkm_avd/boot.d/*.sh`
  in name order with `/system/bin/sh`, as root, once per boot. It also runs them after
  `avd-ksu susfs` loads a freshly installed module (stage `now`).
- Environment: `SUSFS_STAGE` (`post-fs-data`, `service` or `now`), `SUSFS_VERSION` (e.g. `v2.3.0`),
  `PATH` starting with `/data/adb/ksu/bin:/system/bin`. Hooks run under `/system/bin/sh` (mksh),
  not KernelSU's BusyBox shell, so plain `mkdir`, `cp` etc. are the system's (toybox).
- Up to the preview `v3.4.2-110-g2eed7e95`, BusyBox's `mkdir -p` fails while SUSFS is loaded on 6.6
  and 6.12 kernels (`mkdir: can't create directory '/': Invalid argument`: SUSFS answered `mkdir("/")`
  with `EINVAL` instead of `EEXIST`). Fixed in the fork's `4d58e755` and the previews built after it.
  To work with those older previews too, create directories with toybox's `mkdir -p` (plain `mkdir`
  in a hook), not `busybox mkdir -p`.
- Each hook's output and exit status go to `load.log`. A failing hook does not stop the others or
  change the module card.
- Hooks at post-fs-data block the boot: keep them short (apply rules, no waiting or network).
- The directory is outside the module, so it survives module updates and reinstalls. A front-end
  installs its own hook there and removes it when it is uninstalled. Name it `<NN>-<front-end id>.sh`.
- Not run when the module is disabled, in safe mode, or when no SUSFS build matches the kernel.

## Limits a front-end should know

- **16 KB page images** (API 35 `_ps16k`, 36.0 16 KB, 37.1, 37.2): the KernelSU-Next manager cannot
  open modules there (empty module list), so a module WebUI cannot be reached. Everything above still
  works from a root shell.
- **A13 and A14** hide paths only partly (no IBT on those kernels): see [the SUSFS details](susfs.md#details).
- Hiding applies to app processes (uid ≥ 10000) that KernelSU unmounts, not to `adb shell` or root:
  check a rule from an app, not from a shell.
- The bootconfig spoof cannot be switched off until the next boot.
