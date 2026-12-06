#!/system/bin/sh
# Installer hook, sourced by the KernelSU module installer ($MODPATH, $KSU, $ARCH, ui_print, abort).
[ "$KSU" = true ] || abort "- KernelSU (Next) required"
[ "$ARCH" = x64 ] || abort "- x86_64 AVDs only (this device: $ARCH)"

REL=$(cat /proc/sys/kernel/osrelease)
KO=
while read -r rel file; do
  [ "$rel" = "$REL" ] && KO=$file && break
done < "$MODPATH/kos"
if [ -n "$KO" ]; then
  ui_print "- kernel $REL -> $KO"
elif [ -d /sys/module/susfs_guard_lkm ]; then
  # A loaded SUSFS may spoof the release string, so a mismatch proves nothing here.
  ui_print "! kernel $REL is not in this module, but SUSFS is loaded and may spoof it"
  ui_print "! installing anyway; check load.log after a restart"
else
  ui_print "! no SUSFS build for kernel $REL. Supported:"
  while read -r rel file; do ui_print "    $rel"; done < "$MODPATH/kos"
  abort "- wrong AVD kernel for this release"
fi

# Older avd-ksu.py versions loaded SUSFS from a post-fs-data.d script; this module replaces it.
LEGACY=/data/adb/post-fs-data.d/50-susfs-guard.sh
if [ -f "$LEGACY" ] && grep -q 'insmod /data/adb/susfs_guard_lkm.ko' "$LEGACY"; then
  rm -f "$LEGACY" /data/adb/susfs_guard_lkm.ko
  ui_print "- removed the boot script of avd-ksu.py susfs --legacy"
fi

set_perm_recursive "$MODPATH" 0 0 0755 0644
for f in load.sh run-hooks.sh post-fs-data.sh service.sh uninstall.sh bin/ksu_susfs; do set_perm "$MODPATH/$f" 0 0 0755; done

# ksu_susfs, the SUSFS command-line tool (GPL-3.0, see SOURCES.txt), at the path front-ends and
# scripts call. load.sh puts it back at every boot if it goes missing or gets replaced.
CLI=/data/adb/ksu/bin/ksu_susfs
if [ -e "$CLI" ] && ! cmp -s "$MODPATH/bin/ksu_susfs" "$CLI"; then
  ui_print "- replacing the existing $CLI (other builds do not match this kernel's SUSFS)"
fi
mkdir -p /data/adb/ksu/bin && cp -f "$MODPATH/bin/ksu_susfs" "$CLI" && chmod 0755 "$CLI" \
  && ui_print "- installed $CLI (try: su -c 'ksu_susfs show version')"
# Front-ends' boot hooks (docs/susfs-interface.md); front-ends own what is in there, so uninstall
# leaves it. /system/bin/mkdir: this script runs under BusyBox, whose `mkdir -p` fails with
# "Invalid argument" while a SUSFS of v3.4.2-110 or older is loaded (mkdir("/") got EINVAL).
HOOKS=/data/adb/susfs_guard_lkm_avd
/system/bin/mkdir -p "$HOOKS/boot.d" && chmod 0700 "$HOOKS" "$HOOKS/boot.d"
ui_print "- loads at every boot; the module card shows the result"
