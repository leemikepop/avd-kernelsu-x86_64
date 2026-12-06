#!/system/bin/sh
# Run the front-ends' boot hooks once SUSFS is up: every boot.d/*.sh, in name order, at most once
# per boot (docs/susfs-interface.md, "Boot hooks").
#   run-hooks.sh <stage> <SUSFS version>
# load.sh calls it with its stdout on load.log. A hook's failure is logged and nothing else: it
# neither stops the other hooks nor changes the module card. Always exits 0.
STAGE=$1
VERSION=$2
HOOK_DIR=${HOOK_DIR:-/data/adb/susfs_guard_lkm_avd/boot.d}
BOOT_ID_FILE=${BOOT_ID_FILE:-/proc/sys/kernel/random/boot_id}
# Not in the module directory: `avd-ksu.py susfs` runs load.sh from modules_update/, later boots
# run it from modules/, and one boot must not run the hooks from both.
STAMP=${STAMP:-/data/adb/susfs_guard_lkm_avd/hooks.boot_id}
HOOK_SH=${HOOK_SH:-/system/bin/sh}

boot_id=$(cat "$BOOT_ID_FILE" 2>/dev/null)
if [ -n "$boot_id" ] && [ "$(cat "$STAMP" 2>/dev/null)" = "$boot_id" ]; then
  echo "hooks already ran this boot"
  exit 0
fi
# Stamp first: a hook that crashes the shell must not get a second run in this boot.
mkdir -p "${STAMP%/*}" && echo "$boot_id" > "$STAMP"

header=
for f in "$HOOK_DIR"/*.sh; do
  [ -f "$f" ] || continue
  [ -n "$header" ] || { echo "[hooks] $STAGE"; header=1; }
  name=${f##*/}
  echo "hook $name: start"
  # Own process per hook (a hook's `exit` or `cd` stays its own), no stdin (a hook that reads
  # would block the boot). Run by /system/bin/sh (mksh), not KernelSU's BusyBox ash, with
  # /system/bin on PATH: plain `mkdir` and friends are toybox's, not BusyBox applets.
  SUSFS_STAGE=$STAGE SUSFS_VERSION=$VERSION PATH="/data/adb/ksu/bin:/system/bin:$PATH" \
    "$HOOK_SH" "$f" </dev/null 2>&1
  echo "hook $name: exit $?"
done
exit 0
