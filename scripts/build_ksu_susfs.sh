#!/usr/bin/env bash
# Build the vendored ksu_susfs (third_party/ksu_susfs) for x86_64 Android.
#   build_ksu_susfs.sh <android-ndk-dir> <out-file>
# Same compiler flags as upstream's Android.mk, plus 16 KB LOAD alignment: the 16 KB page-size
# images (API 35/36.0 _ps16k, 37.1, 37.2) cannot exec an ELF aligned to 4 KB, which is x86_64
# ld.lld's default. Fails if any LOAD segment ends up below 16 KB.
set -euo pipefail
[ $# -eq 2 ] || { sed -n '2,3p' "$0"; exit 2; }
NDK=$1; OUT=$2
SRC=$(cd "$(dirname "$0")/../third_party/ksu_susfs" && pwd)

BIN=
for host in linux-x86_64 darwin-x86_64 windows-x86_64; do
  [ -d "$NDK/toolchains/llvm/prebuilt/$host/bin" ] && BIN=$NDK/toolchains/llvm/prebuilt/$host/bin && break
done
[ -n "$BIN" ] || { echo "no LLVM toolchain under $NDK/toolchains/llvm/prebuilt" >&2; exit 1; }
EXE=; [ -e "$BIN/clang.exe" ] && EXE=.exe
# API 26 like ksuinit: the AVDs this serves are API 33+, nothing newer is needed.
CC=("$BIN/clang$EXE" --target=x86_64-linux-android26)
READELF=$BIN/llvm-readelf$EXE

mkdir -p "$(dirname "$OUT")"
"${CC[@]}" -I"$SRC/includes" -O3 -fstack-protector-strong -D_FORTIFY_SOURCE=2 -fPIE -pie \
  -flto=thin -ffunction-sections -fdata-sections -fvisibility=hidden \
  -Wl,--gc-sections -Wl,-z,max-page-size=16384 -s \
  -o "$OUT" "$SRC"/*.c "$SRC"/features/*.c

aligns=$("$READELF" -lW "$OUT" | awk '$1 == "LOAD" { print $NF }')
[ -n "$aligns" ] || { echo "no LOAD segments in $OUT" >&2; exit 1; }
for a in $aligns; do
  [ $((a)) -ge 16384 ] || { echo "$OUT: LOAD align $a < 16 KB" >&2; exit 1; }
done
echo "$OUT: x86_64 ksu_susfs, LOAD segments aligned to $(echo $aligns | tr '\n' ' ')"
