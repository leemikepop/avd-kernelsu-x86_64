#!/system/bin/sh
# Run by KernelSU when the module is removed: delete the ksu_susfs it installed, but not a
# different build another module has put there since.
MODDIR=${0%/*}
CLI=/data/adb/ksu/bin/ksu_susfs
cmp -s "$MODDIR/bin/ksu_susfs" "$CLI" && rm -f "$CLI"
exit 0
