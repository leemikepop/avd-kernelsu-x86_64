#!/usr/bin/env python3
"""avd-ksu: root a stock Android Studio AVD (x86_64) with KernelSU / KernelSU-Next LKM.

Only the system image's ramdisk.img is patched; the kernel stays stock. The kernelsu.ko
for each AVD kernel is built in CI against that kernel's exact source and published in
this repository's GitHub Releases, together with host ksud binaries.

  python avd-ksu.py list
  python avd-ksu.py patch  --avd <name> [--variant kernelsu|kernelsu-next|kernelsu-next-susfs] [--version vX.Y.Z]
  python avd-ksu.py restore --avd <name>
  python avd-ksu.py status --avd <name>
  python avd-ksu.py susfs  [--serial emulator-5554] [--version V] [--push | --legacy | --remove]   (kernelsu-next-susfs only)
  python avd-ksu.py ksud   [--serial emulator-5554] [--variant kernelsu-next|kernelsu-next-susfs] [--version V]   (16 KB images)

Standard library only. Python 3.8+.
"""
import argparse
import hashlib
import json
import os
import platform
import re
import shutil
import stat
import struct
import subprocess
import sys
import tempfile
import time
import urllib.request
from pathlib import Path

REPO = os.environ.get("AVD_KSU_REPO", "leemikepop/avd-kernelsu-x86_64")
VARIANTS = ("kernelsu", "kernelsu-next", "kernelsu-next-susfs")
SUSFS_VARIANT = "kernelsu-next-susfs"   # preview: KernelSU-Next fork + the SUSFS guard LKM
SUSFS_MODULE_ID = "susfs_guard_lkm_avd"   # the release's susfs_guard_lkm_avd-x86_64-*.zip (susfs-module/)
SUSFS_KO = "/data/adb/susfs_guard_lkm.ko"                    # --legacy install
SUSFS_SCRIPT = "/data/adb/post-fs-data.d/50-susfs-guard.sh"  # --legacy install
STOCK_SUFFIX = ".stock"          # our backup of the untouched ramdisk
STAMP = ".avd-ksu.json"          # written next to ramdisk.img after patching
CACHE = Path(os.environ.get("AVD_KSU_CACHE", Path.home() / ".cache" / "avd-ksu"))


def die(msg):
    sys.exit(f"error: {msg}")


# ---------------------------------------------------------------- SDK / AVD discovery
def sdk_root():
    for k in ("ANDROID_SDK_ROOT", "ANDROID_HOME"):
        if os.environ.get(k) and Path(os.environ[k]).is_dir():
            return Path(os.environ[k])
    home = Path.home()
    for p in (Path(os.environ.get("LOCALAPPDATA", home)) / "Android" / "Sdk",
              home / "Library" / "Android" / "sdk", home / "Android" / "Sdk"):
        if p.is_dir():
            return p
    die("Android SDK not found; set ANDROID_SDK_ROOT")


def avd_home():
    if os.environ.get("ANDROID_AVD_HOME"):
        return Path(os.environ["ANDROID_AVD_HOME"])
    base = Path(os.environ.get("ANDROID_USER_HOME", Path.home() / ".android"))
    return base / "avd"


def read_ini(p):
    out = {}
    for line in Path(p).read_text(encoding="utf-8", errors="replace").splitlines():
        if "=" in line:
            k, v = line.split("=", 1)
            out[k.strip()] = v.strip()
    return out


def list_avds():
    avds = {}
    home = avd_home()
    for ini in sorted(home.glob("*.ini")):
        meta = read_ini(ini)
        path = Path(meta.get("path", home / (ini.stem + ".avd")))
        if not path.is_dir():
            path = home / (ini.stem + ".avd")
        cfg = path / "config.ini"
        if cfg.exists():
            avds[ini.stem] = read_ini(cfg)
    return avds


def image_dir_of(avd_cfg):
    sysdir = avd_cfg.get("image.sysdir.1", "").replace("\\", "/").strip("/")
    if not sysdir:
        die("AVD config has no image.sysdir.1")
    p = sdk_root() / sysdir
    if not (p / "kernel-ranchu").exists():
        die(f"{p} has no kernel-ranchu")
    return p


def kernel_release(kernel_path):
    d = Path(kernel_path).read_bytes()[:0x10000]
    if d[0x202:0x206] != b"HdrS":
        die(f"{kernel_path} is not an x86 bzImage (arm64 AVDs are not supported)")
    off = struct.unpack_from("<H", d, 0x20E)[0] + 0x200
    return d[off:d.index(b"\0", off)].decode().split(" ")[0]


# ---------------------------------------------------------------- release assets
def http_json(url):
    req = urllib.request.Request(url, headers={"Accept": "application/vnd.github+json",
                                               "User-Agent": "avd-ksu"})
    tok = os.environ.get("GITHUB_TOKEN")
    if tok:
        req.add_header("Authorization", f"Bearer {tok}")
    with urllib.request.urlopen(req, timeout=60) as r:
        return json.load(r)


def version_key(ver):
    """'v3.4.2' -> (3, 4, 2); non-numeric parts sort first."""
    return tuple(int(p) if p.isdigit() else -1 for p in re.split(r"[.\-]", ver.lstrip("v")))


def find_release(variant, version):
    """The release for an exact version, or the highest non-prerelease version (the highest
    prerelease when the variant has no other kind, as for the kernelsu-next-susfs preview)."""
    prefix = f"{variant}-"
    candidates, pre = [], []
    for page in range(1, 11):
        rels = http_json(f"https://api.github.com/repos/{REPO}/releases?per_page=100&page={page}")
        for rel in rels:
            tag = rel["tag_name"]
            if rel.get("draft") or not tag.startswith(prefix):
                continue
            ver = tag[len(prefix):]
            if not ver.startswith("v"):          # "kernelsu-" must not match "kernelsu-next-..."
                continue
            if version is not None:
                if ver == version:
                    return rel
            else:
                (pre if rel.get("prerelease") else candidates).append((version_key(ver), rel))
        if len(rels) < 100:
            break
    if candidates or pre:
        return max(candidates or pre, key=lambda c: c[0])[1]
    die(f"no release for {variant} {version or '(latest)'} in {REPO}")


class Assets:
    """Release assets, from GitHub or from a local directory (--assets-dir)."""

    def __init__(self, variant, version, local_dir=None):
        self.local = Path(local_dir) if local_dir else None
        if self.local:
            self.files = {p.name: p for p in self.local.iterdir()}
            self.version = version or self._guess_version(variant)
        else:
            rel = find_release(variant, version)
            self.version = rel["tag_name"][len(variant) + 1:]
            self.files = {a["name"]: a["browser_download_url"] for a in rel["assets"]}
            print(f"release: {rel['tag_name']}  ({rel['html_url']})")
        self.variant = variant
        self.sums = {}
        if "SHA256SUMS" in self.files:
            # Always fetched fresh: a release re-published with --clobber changes it.
            for line in self.get("SHA256SUMS", fresh=True).read_text().splitlines():
                h, n = line.split(maxsplit=1)
                self.sums[n.lstrip("*")] = h

    def _guess_version(self, variant):
        for n in self.files:
            if n.startswith(f"ksud-{variant}-v"):
                return n[len(f"ksud-{variant}-"):].split("-")[0]
        die("cannot determine version from --assets-dir; pass --version")

    def _download(self, name, path):
        path.parent.mkdir(parents=True, exist_ok=True)
        print(f"download {name}")
        tmp = path.with_suffix(path.suffix + ".part")
        with urllib.request.urlopen(self.files[name], timeout=300) as r, open(tmp, "wb") as f:
            shutil.copyfileobj(r, f)
        tmp.replace(path)

    def _hash_ok(self, name, path):
        return name not in self.sums or hashlib.sha256(path.read_bytes()).hexdigest() == self.sums[name]

    def get(self, name, fresh=False):
        if name not in self.files:
            die(f"asset {name} not in release (available: {', '.join(sorted(self.files))})")
        if self.local:
            path = self.files[name]
            if not self._hash_ok(name, path):
                die(f"sha256 mismatch for {name}")
            return path
        path = CACHE / self.variant / self.version / name
        downloaded = fresh or not path.exists()
        if downloaded:
            self._download(name, path)
        if not self._hash_ok(name, path) and not downloaded:
            # Cached copy from an earlier publish of this release: fetch it again once.
            self._download(name, path)
        if not self._hash_ok(name, path):
            path.unlink()
            die(f"sha256 mismatch for {name}")
        return path


def manager_name(variant):
    return "KernelSU" if variant == "kernelsu" else "KernelSU Next"


def manager_hint(variant, version):
    if variant == SUSFS_VARIANT:
        return (f"the KernelSU Next manager APK attached to the {variant}-{version} release, "
                f"then `python avd-ksu.py susfs --version {version}` with the AVD running")
    return f"the {manager_name(variant)} manager ({version})"


def host_triple():
    m = platform.machine().lower()
    arch = "aarch64" if m in ("arm64", "aarch64") else "x86_64"
    if sys.platform == "win32":
        return "x86_64-pc-windows-gnu", ".exe"
    if sys.platform == "darwin":
        return f"{arch}-apple-darwin", ""
    return f"{arch}-unknown-linux-musl", ""


def match_target(targets, release):
    for t in targets["targets"]:
        if release == t["kernel_release"] or release.endswith("-ab" + t["build_id"]):
            return t
    known = "\n  ".join(f"{t['id']}: {t['kernel_release']}" for t in targets["targets"])
    die(f"no prebuilt LKM for kernel {release}.\nSupported kernels:\n  {known}\n"
        "Update the system image in SDK Manager, or open an issue with this kernel string.")


# ---------------------------------------------------------------- commands
def resolve_image(a):
    if a.image_dir:
        return Path(a.image_dir)
    if not a.avd:
        die("pass --avd <name> (see `list`) or --image-dir")
    avds = list_avds()
    if a.avd not in avds:
        die(f"AVD {a.avd!r} not found in {avd_home()}; known: {', '.join(avds)}")
    return image_dir_of(avds[a.avd])


def ramdisk_state(img):
    rd = img / "ramdisk.img"
    stamp = img / STAMP
    if stamp.exists():
        s = json.loads(stamp.read_text())
        return f"patched with {s['variant']} {s['version']} ({s['target']})"
    if (img / ("ramdisk.img" + STOCK_SUFFIX)).exists():
        return "has avd-ksu backup but no stamp (unknown state)"
    if (img / "ramdisk.img.backup").exists():
        return "probably patched by rootAVD/Magisk (ramdisk.img.backup present)"
    return "stock" if rd.exists() else "missing ramdisk.img"


def cmd_list(a):
    avds = list_avds()
    if not avds:
        print(f"no AVDs in {avd_home()}")
    for name, cfg in avds.items():
        try:
            img = image_dir_of(cfg)
            rel = kernel_release(img / "kernel-ranchu")
            print(f"{name:24} {cfg.get('abi.type', '?'):8} {rel}\n{'':24} {img}\n{'':24} ramdisk: {ramdisk_state(img)}")
        except SystemExit as e:
            print(f"{name:24} ({e})")


def cmd_status(a):
    img = resolve_image(a)
    print(f"image:   {img}\nkernel:  {kernel_release(img / 'kernel-ranchu')}\nramdisk: {ramdisk_state(img)}")


def stock_source(img):
    """Pick the untouched ramdisk to patch from."""
    ours = img / ("ramdisk.img" + STOCK_SUFFIX)
    if ours.exists():
        return ours
    if (img / "ramdisk.img.backup").exists():
        print("note: ramdisk.img.backup found (rootAVD/Magisk); using it as the stock ramdisk")
        return img / "ramdisk.img.backup"
    return img / "ramdisk.img"


def cmd_patch(a):
    img = resolve_image(a)
    rel = kernel_release(img / "kernel-ranchu")
    assets = Assets(a.variant, a.version, a.assets_dir)
    targets = json.loads(assets.get("avd-targets.json").read_text(encoding="utf-8"))
    t = match_target(targets, rel)
    print(f"kernel {rel} -> target {t['id']} (KMI {t['kmi']})")
    cmdline = img / "kernel_cmdline.txt"
    v = assets.version
    ksud16k = None
    if a.variant.startswith("kernelsu-next") and cmdline.exists() and "page_shift=14" in cmdline.read_text():
        which = "KernelSU-Next's manager" if a.variant == "kernelsu-next" else \
            "The KernelSU-Next manager attached to this preview"
        if android_ksud_name(a.variant, v) in assets.files:
            # The manager can neither install /data/adb/ksud nor grant root to Shell here (it has no
            # root itself until ksud exists). `ksud` installs the release's 16 KB aligned build from
            # adb shell, so that one step needs --allow-shell; afterwards the manager works.
            ksud_cmd = f"python avd-ksu.py ksud --variant {a.variant} --version {v}"
            if a.allow_shell:
                ksud16k = (f"     16 KB image: then run `{ksud_cmd}`. Afterwards you can patch again\n"
                           "     without --allow-shell to turn root for adb shell off; root stays installed.\n")
            else:
                ksud16k = (f"     16 KB image: {which} cannot install /data/adb/ksud here, and the step\n"
                           "     that does needs root for adb shell. Patch once with --allow-shell, boot it,\n"
                           f"     run `{ksud_cmd}`, then come back to this ramdisk.\n")
            print(f"note: 16 KB image. {which} ships a ksud that is not 16 KB aligned; "
                  "`avd-ksu.py ksud` installs this release's 16 KB aligned one (see the steps below).")
        else:
            msg = (f"this is a 16 KB image. {which} ships a ksud that is not 16 KB aligned, "
                   "and this release has no 16 KB aligned ksud to replace it, so root will not activate "
                   "(KernelSU works).")
            if a.variant == SUSFS_VARIANT and not a.force:
                die(msg + " Pass --force to patch it anyway.")
            print(f"warning: {msg} Continuing anyway.")

    ko = Path(a.ko) if a.ko else assets.get(f"{t['id']}_{a.variant}-{v}_kernelsu.ko")
    triple, ext = host_triple()
    ksud = Path(a.ksud) if a.ksud else assets.get(f"ksud-{a.variant}-{v}-{triple}{ext}")
    ksuinit = assets.get(f"ksuinit-x86_64-{a.variant}-{v}")
    if os.name != "nt":
        ksud.chmod(ksud.stat().st_mode | stat.S_IEXEC)

    src = stock_source(img)
    with tempfile.TemporaryDirectory() as tmp:
        work_in = Path(tmp) / "ramdisk.img"
        shutil.copy2(src, work_in)
        cmd = [str(ksud), "boot-patch", "-b", str(work_in), "--ramdisk", "--arch", "x86_64",
               "-m", str(ko), "-i", str(ksuinit), "--kmi", t["kmi"], "-o", tmp, "--out-name", "patched.img"]
        if a.allow_shell:
            cmd.append("--allow-shell")
        print("$ " + " ".join(cmd))
        r = subprocess.run(cmd)
        out = Path(tmp) / "patched.img"
        if r.returncode != 0 or not out.exists():
            die("ksud boot-patch failed (a Magisk-patched ramdisk needs its original; see README)")
        if a.out:
            shutil.copy2(out, a.out)
            print(f"\nwrote {a.out}\nNext steps:\n"
                  f"  1. emulator -avd <name> -ramdisk \"{a.out}\" -no-snapshot-load\n"
                  f"  2. Install and open {manager_hint(a.variant, assets.version)}.\n"
                  + (ksud16k or "") +
                  "  3. Restart once so ksud's boot stages run: Reboot from the manager, or close the "
                  "emulator and start it again with the same command (if a reboot hangs).")
            return
        backup = img / ("ramdisk.img" + STOCK_SUFFIX)
        if not backup.exists():
            shutil.copy2(src, backup)
            print(f"backup: {backup}")
        shutil.copy2(out, img / "ramdisk.img")
    (img / STAMP).write_text(json.dumps({"variant": a.variant, "version": v, "target": t["id"],
                                         "kernel": rel}, indent=2))
    print(f"\npatched {img / 'ramdisk.img'}\n"
          "Every AVD using this system image is affected. Next steps:\n"
          "  1. Cold boot the AVD (Device Manager > Cold Boot Now, or emulator -no-snapshot-load).\n"
          f"  2. Install and open {manager_hint(a.variant, v)}.\n"
          + (ksud16k or "") +
          "     Then restart once: Reboot from the manager, or cold-boot it again.\n"
          "  3. Undo any time with: python avd-ksu.py restore --avd <name>")


def adb_cmd(serial):
    exe = sdk_root() / "platform-tools" / ("adb.exe" if os.name == "nt" else "adb")
    return [str(exe) if exe.exists() else "adb"] + (["-s", serial] if serial else [])


def android_ksud_name(variant, version):
    return f"ksud-{variant}-{version}-x86_64-linux-android"


def cmd_ksud(a):
    """Install the release's 16 KB aligned on-device ksud as /data/adb/ksud on a running AVD.
    For KernelSU-Next on 16 KB images, whose manager's libksud.so cannot run there:
    without /data/adb/ksud there is no `su`, no boot stages, and the manager itself has no root.
    adb shell must be allowed root, so the ramdisk needs --allow-shell for this step: this ksud asks
    the kernel for root (`ksud debug su`) and copies itself into place (`ksud install`)."""
    adb = adb_cmd(a.serial)

    def run(*args):
        r = subprocess.run(adb + list(args), capture_output=True, text=True)
        if r.returncode != 0:
            die(f"adb {' '.join(args)} failed: {(r.stderr or r.stdout).strip()}")
        return r.stdout.replace("\r", "")

    assets = Assets(a.variant, a.version, a.assets_dir)
    name = android_ksud_name(a.variant, assets.version)
    if name not in assets.files:
        die(f"{a.variant} {assets.version} has no 16 KB aligned ksud ({name}); use a newer release")
    tmp = "/data/local/tmp/avd-ksu"
    run("shell", f"rm -rf {tmp} && mkdir -p {tmp}")
    run("push", str(assets.get(name)), f"{tmp}/ksud")
    # `ksud debug su` gets root through the kernel's GRANT_ROOT call (allowed for the shell when it
    # is in the allowlist or allow_shell is set) and runs a root shell that reads the commands from
    # stdin. Its `su` mode would not work: that expects the kernel to have escalated the exec of
    # /system/bin/su already, which needs /data/adb/ksud to exist.
    out = run("shell", f"chmod 755 {tmp}/ksud && "
                       f"echo '{tmp}/ksud install && /data/adb/ksud --version' | {tmp}/ksud debug su 2>&1; "
                       f"rc=$?; rm -rf {tmp}; echo rc=$rc").strip()
    print(out)
    if not out.endswith("rc=0"):
        die("adb shell did not get root: patch the ramdisk with --allow-shell, start the emulator with "
            "it, and run this again (until ksud is installed, the manager cannot grant root to Shell)")
    print("installed /data/adb/ksud. Close the emulator and start it again (cold boot) so its boot "
          "stages run; the manager and root for apps then work. You can now boot a ramdisk patched "
          "without --allow-shell: ksud stays installed and root for adb shell goes off again.")


def cmd_susfs(a):
    """Install the SUSFS guard LKM on a running, rooted kernelsu-next-susfs AVD and load it now.
    Default: the release's KernelSU module zip (shown in the manager, loads at every boot).
    --legacy: copy the matching .ko to /data/adb and load it from a post-fs-data.d script."""
    adb = adb_cmd(a.serial)

    def run(*args, **kw):
        r = subprocess.run(adb + list(args), capture_output=True, text=True, **kw)
        if r.returncode != 0:
            die(f"adb {' '.join(args)} failed: {(r.stderr or r.stdout).strip()}")
        return r.stdout.replace("\r", "")

    def root(script):
        with tempfile.TemporaryDirectory() as tmp:
            f = Path(tmp) / "avd-ksu-susfs.sh"
            f.write_bytes(script.encode())
            run("push", str(f), "/data/local/tmp/avd-ksu-susfs.sh")
        return run("shell", "su -c 'sh /data/local/tmp/avd-ksu-susfs.sh; rm -f /data/local/tmp/avd-ksu-susfs.sh'")

    if a.push:
        # No root needed: copy the module zip to the AVD's Download folder and let the user install
        # it from the manager (Module > Install), where it can later be disabled or uninstalled.
        assets = Assets(SUSFS_VARIANT, a.version, a.assets_dir)
        zname = f"{SUSFS_MODULE_ID}-x86_64-{assets.version}.zip"
        if zname not in assets.files:
            die(f"{SUSFS_VARIANT} {assets.version} has no {zname} (older release); use --legacy")
        if run("shell", "getconf PAGESIZE").strip() == "16384":
            # The manager installs and lists modules with its own libksud.so, which is 4 KB aligned:
            # on 16 KB images "Module > Install" fails (error 139) and the module list stays empty.
            die("this is a 16 KB image: the KernelSU-Next manager cannot install or list modules here. "
                "Boot the ramdisk patched with --allow-shell and run `python avd-ksu.py susfs` instead "
                "(remove it later with `susfs --remove`).")
        dest = f"/sdcard/Download/{zname}"
        src = assets.get(zname)
        for attempt in range(10):  # right after boot, shared storage may not be mounted yet
            r = subprocess.run(adb + ["push", str(src), dest], capture_output=True, text=True)
            if r.returncode == 0:
                break
            time.sleep(3)
        else:
            die(f"adb push to {dest} failed: {(r.stderr or r.stdout).strip()}")
        print(f"copied {zname} to {dest}.\nIn the KernelSU-Next manager: Module > + > Downloads > pick the "
              "zip > OK, then Reboot. The module card shows whether SUSFS loaded; disable or uninstall it "
              "there.")
        return

    if run("shell", "su -c 'id -u'").strip() != "0":
        die("`su` did not give root; finish the manager setup of the patched AVD first")
    # The preview's manager installs a ksud built from a dev commit ("3.4.2-100-ga6c81fa4"); a
    # release ksud ("3.4.2", "3.3.1") means the AVD runs a regular kernelsu.ko, which this
    # module was not built against.
    ksud_ver = run("shell", "su -c '/data/adb/ksud --version'").strip()
    # A dev build reports "3.4.2-100-ga6c81fa4", or only its commit ("2eed7e95") when built from a
    # checkout without tags, like the preview's 16 KB ksud (`avd-ksu.py ksud`).
    dev_build = re.search(r"-\d+-g[0-9a-f]+", ksud_ver) or re.match(r"(?:ksud )?[0-9a-f]{7,40}(?:\s|$)", ksud_ver)
    if not a.remove and not a.force and not dev_build:
        die(f"/data/adb/ksud reports {ksud_ver!r}: this AVD looks rooted with a regular release. "
            f"Patch it with --variant {SUSFS_VARIANT} and install that release's manager, "
            "or pass --force.")
    if a.remove:
        print(root(f"""rm -f {SUSFS_SCRIPT} {SUSFS_KO}
if [ -d /data/adb/modules/{SUSFS_MODULE_ID} ] || [ -d /data/adb/modules_update/{SUSFS_MODULE_ID} ]; then
  /data/adb/ksud module uninstall {SUSFS_MODULE_ID}
fi
[ -d /sys/module/susfs_guard_lkm ] && /data/adb/ksud susfs unload
echo "removed (the module directory goes away at the next restart)"
""").strip())
        return

    if not a.legacy:
        assets = Assets(SUSFS_VARIANT, a.version, a.assets_dir)
        zname = f"{SUSFS_MODULE_ID}-x86_64-{assets.version}.zip"
        if zname not in assets.files:
            die(f"{SUSFS_VARIANT} {assets.version} has no {zname} (older release); use --legacy")
        run("push", str(assets.get(zname)), "/data/local/tmp/susfs-module.zip")
        staged = f"/data/adb/modules_update/{SUSFS_MODULE_ID}"
        out = root(f"""/data/adb/ksud module install /data/local/tmp/susfs-module.zip
rc=$?
rm -f /data/local/tmp/susfs-module.zip
[ "$rc" = 0 ] || {{ echo "module install failed: rc=$rc"; exit 1; }}
# Load the staged copy now instead of waiting for a restart (no-op when SUSFS is already up).
if [ -d /sys/module/susfs_guard_lkm ]; then
  echo "SUSFS already loaded: $(/data/adb/ksud susfs version); the module takes over at the next restart"
else
  /system/bin/sh {staged}/load.sh now
  tail -n 3 {staged}/load.log
  if [ -d /sys/module/susfs_guard_lkm ]; then echo "SUSFS loaded: $(/data/adb/ksud susfs version)"
  else echo "SUSFS NOT loaded"; fi
fi
""")
        print(out.strip())
        if "module install failed" in out or "SUSFS NOT loaded" in out:
            die("SUSFS module install or load failed (see above)")
        print(f"installed module {SUSFS_MODULE_ID}: it loads at every boot and shows up in the manager's "
              "module list.\nRemove with: python avd-ksu.py susfs --remove")
        return

    # --legacy. Prefer the AVD's kernel-ranchu: a loaded SUSFS may spoof `uname -r`.
    rel = kernel_release(resolve_image(a) / "kernel-ranchu") if (a.avd or a.image_dir) \
        else run("shell", "uname -r").strip()
    assets = Assets(SUSFS_VARIANT, a.version, a.assets_dir)
    targets = json.loads(assets.get("avd-targets.json").read_text(encoding="utf-8"))
    t = match_target(targets, rel)
    print(f"kernel {rel} -> target {t['id']} (KMI {t['kmi']})")
    ko = Path(a.ko) if a.ko else assets.get(f"{t['id']}_{SUSFS_VARIANT}-{assets.version}_susfs_guard_lkm.ko")
    run("push", str(ko), "/data/local/tmp/susfs_guard_lkm.ko")
    out = root(f"""set -e
cp /data/local/tmp/susfs_guard_lkm.ko {SUSFS_KO}
rm -f /data/local/tmp/susfs_guard_lkm.ko
chmod 600 {SUSFS_KO}
mkdir -p /data/adb/post-fs-data.d
printf '#!/system/bin/sh\\n/data/adb/ksud insmod {SUSFS_KO}\\n' > {SUSFS_SCRIPT}
chmod 755 {SUSFS_SCRIPT}
[ -d /sys/module/susfs_guard_lkm ] && /data/adb/ksud susfs unload >/dev/null
/data/adb/ksud insmod {SUSFS_KO}
echo "susfs version: $(/data/adb/ksud susfs version) ($(/data/adb/ksud susfs variant))"
""")
    print(out.strip())
    print(f"installed {SUSFS_KO}; {SUSFS_SCRIPT} loads it at every boot.\n"
          "Remove with: python avd-ksu.py susfs --remove")


def cmd_restore(a):
    img = resolve_image(a)
    backup = img / ("ramdisk.img" + STOCK_SUFFIX)
    if not backup.exists():
        die(f"no {backup.name} in {img}; nothing to restore")
    shutil.copy2(backup, img / "ramdisk.img")
    backup.unlink()
    (img / STAMP).unlink(missing_ok=True)
    print(f"restored stock ramdisk in {img}; cold boot the AVD")


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    sub.add_parser("list", help="list AVDs, their kernels and ramdisk state")
    for name in ("patch", "restore", "status"):
        p = sub.add_parser(name)
        p.add_argument("--avd", help="AVD name (see `list`)")
        p.add_argument("--image-dir", help="system image dir instead of --avd")
        if name == "patch":
            p.add_argument("--variant", choices=VARIANTS, default="kernelsu")
            p.add_argument("--version", help="upstream version tag, e.g. v3.3.1 (default: latest)")
            p.add_argument("--out", help="write the patched ramdisk here instead of replacing the SDK one")
            p.add_argument("--allow-shell", action="store_true", help="pass --allow-shell to ksud")
            p.add_argument("--force", action="store_true", help="patch even where root is known not to work")
            p.add_argument("--assets-dir", help=argparse.SUPPRESS)  # local release assets (testing)
            p.add_argument("--ko", help=argparse.SUPPRESS)
            p.add_argument("--ksud", help=argparse.SUPPRESS)
    p = sub.add_parser("ksud", help="install the release's 16 KB aligned ksud on a running KernelSU-Next AVD "
                                    "(16 KB images)")
    p.add_argument("--serial", help="adb serial, e.g. emulator-5554 (default: the only device)")
    p.add_argument("--variant", choices=("kernelsu-next", SUSFS_VARIANT), default="kernelsu-next")
    p.add_argument("--version", help="release version (default: latest); use the one the AVD was patched with")
    p.add_argument("--assets-dir", help=argparse.SUPPRESS)
    p = sub.add_parser("susfs", help="install the SUSFS guard LKM on a running kernelsu-next-susfs AVD")
    p.add_argument("--serial", help="adb serial, e.g. emulator-5554 (default: the only device)")
    p.add_argument("--avd", help="--legacy only: match the AVD's kernel-ranchu instead of `uname -r`")
    p.add_argument("--image-dir", help=argparse.SUPPRESS)
    p.add_argument("--version", help="kernelsu-next-susfs release version (default: latest)")
    p.add_argument("--push", action="store_true",
                   help="only copy the release's module zip to the AVD's Download folder, to install it from "
                        "the manager (no root needed)")
    p.add_argument("--remove", action="store_true", help="unload it and stop loading it at boot")
    p.add_argument("--legacy", action="store_true",
                   help="copy the .ko to /data/adb and load it from post-fs-data.d instead of installing "
                        "the module zip (for releases without the zip)")
    p.add_argument("--force", action="store_true", help="skip the check that the AVD runs kernelsu-next-susfs")
    p.add_argument("--assets-dir", help=argparse.SUPPRESS)
    p.add_argument("--ko", help=argparse.SUPPRESS)
    a = ap.parse_args()
    {"list": cmd_list, "patch": cmd_patch, "restore": cmd_restore, "status": cmd_status,
     "susfs": cmd_susfs, "ksud": cmd_ksud}[a.cmd](a)


if __name__ == "__main__":
    main()
