#!/usr/bin/env bash
# Host test for susfs-module/run-hooks.sh (the boot.d hook runner), with fake paths:
#   bash scripts/test_run_hooks.sh
set -u
RUNNER="$(cd "$(dirname "$0")/.." && pwd)/susfs-module/run-hooks.sh"
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fails=0

setup() {   # fresh hook dir, boot id and stamp for one case
  rm -rf "$T/case"; mkdir -p "$T/case/boot.d"
  export HOOK_DIR="$T/case/boot.d" BOOT_ID_FILE="$T/case/boot_id" STAMP="$T/case/state/hooks.boot_id" HOOK_SH=sh
  echo boot-1 > "$BOOT_ID_FILE"
}
hook() { printf '%s\n' "$2" > "$HOOK_DIR/$1"; }
run() { sh "$RUNNER" "${1:-post-fs-data}" v2.3.0; }
check() {   # check <name> <condition...>
  local name=$1; shift
  if "$@"; then echo "PASS $name"; else echo "FAIL $name"; echo "$out" | sed 's/^/    | /'; fails=$((fails + 1)); fi
}

order_env_status() {
  setup
  hook 20-b.sh 'echo "b $SUSFS_STAGE $SUSFS_VERSION"; exit 3'
  hook 10-a.sh 'echo "a $PATH"'
  out=$(run post-fs-data); rc=$?
  [ $rc = 0 ] || return 1
  echo "$out" | grep -q '^\[hooks\] post-fs-data' || return 1
  echo "$out" | grep -q '^a .*/data/adb/ksu/bin' || return 1
  echo "$out" | grep -q '^a .*/system/bin' || return 1
  echo "$out" | grep -q '^b post-fs-data v2.3.0$' || return 1
  echo "$out" | grep -q '^hook 10-a.sh: exit 0$' || return 1
  echo "$out" | grep -q '^hook 20-b.sh: exit 3$' || return 1
  # 10-a runs before 20-b
  [ "$(echo "$out" | grep -n '^a ' | cut -d: -f1)" -lt "$(echo "$out" | grep -n '^b ' | cut -d: -f1)" ]
}
check order_env_status order_env_status

exit_does_not_stop_others() {
  setup
  hook 10-x.sh 'cd /; exit 1'
  hook 20-y.sh 'echo y'
  out=$(run); [ $? = 0 ] && echo "$out" | grep -q '^y$' && echo "$out" | grep -q '^hook 10-x.sh: exit 1$'
}
check exit_does_not_stop_others exit_does_not_stop_others

ignores_non_sh() {
  setup
  hook notes.txt 'echo SHOULD_NOT_RUN'
  mkdir "$HOOK_DIR/30-dir.sh"
  hook 10-ok.sh 'echo ok'
  out=$(run)
  [ $? = 0 ] && echo "$out" | grep -q '^ok$' && ! echo "$out" | grep -q 'SHOULD_NOT_RUN\|notes.txt\|30-dir'
}
check ignores_non_sh ignores_non_sh

empty_and_missing_dir() {
  setup
  out=$(run); [ $? = 0 ] || return 1
  ! echo "$out" | grep -q '^hook \|^\[hooks\]' || return 1
  setup; HOOK_DIR="$T/case/nope"
  out=$(run); [ $? = 0 ] && ! echo "$out" | grep -q '^hook \|^\[hooks\]'
}
check empty_and_missing_dir empty_and_missing_dir

once_per_boot() {
  setup
  hook 10-count.sh "echo x >> '$T/case/count'"
  out=$(run post-fs-data); out=$(run now)
  echo "$out" | grep -q '^hooks already ran this boot$' || return 1
  [ "$(wc -l < "$T/case/count")" = 1 ] || return 1
  echo boot-2 > "$BOOT_ID_FILE"
  out=$(run post-fs-data)
  [ "$(wc -l < "$T/case/count")" = 2 ]
}
check once_per_boot once_per_boot

[ $fails = 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
