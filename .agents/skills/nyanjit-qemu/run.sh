#!/usr/bin/env bash
# run.sh ARCH BINARY [ARGS...]: run a Linux test binary built with
# GOARCH=ARCH on this arm64 host, under QEMU user mode for the other
# targets and natively for arm64.
#
# One bound only: taskset, then timeout, then QEMU. Do not wrap this in
# another watchdog with the same limit (an outer kill can orphan the inner
# process group). Settings, all optional:
#   NYANJIT_CPUS     CPU list for taskset (default 10-19)
#   NYANJIT_TIMEOUT  seconds before SIGTERM, SIGKILL 10 s later (default 900)
#   NYANJIT_VMEM_KB  ulimit -v in KiB (default 24000000)
#   QEMU_CPU         guest CPU model (default: power10 for ppc64le, max otherwise)
#   NYANJIT_QEMU_BIN directory holding the qemu-* binaries
#   NYANJIT_SYSROOT  sysroot for ARCH (default: the per-arch path below)
set -u
arch=${1:?usage: run.sh ARCH BINARY [ARGS...]}
binary=${2:?usage: run.sh ARCH BINARY [ARGS...]}
shift 2
repo=$(cd "$(dirname "$0")/../../.." && pwd)
tmp=$repo/.agents-workspace/tmp
qbin=${NYANJIT_QEMU_BIN:-$tmp/review-staged-20261106/qemu10/usr/bin}
cpu=max
case $arch in
arm64) runner= sysroot= ;;
amd64) runner=qemu-x86_64 sysroot=$tmp/todo-continue-20261106/sysroot-amd64 ;;
386) runner=qemu-i386 sysroot=$tmp/todo-continue-20261106/sysroot-i386 ;;
riscv64) runner=qemu-riscv64 sysroot=$tmp/stream-flagmask-20261106/sysroot-riscv64 ;;
loong64) runner=qemu-loongarch64 sysroot=$tmp/todo-third-20261106/sysroot-loong64 ;;
ppc64le) runner=qemu-ppc64le sysroot=$tmp/todo-third-20261106/sysroot-ppc64el cpu=power10 ;;
*) echo "run.sh: unknown arch $arch (arm64 amd64 386 riscv64 loong64 ppc64le)" >&2; exit 2 ;;
esac
sysroot=${NYANJIT_SYSROOT:-$sysroot}
ulimit -c 0
ulimit -v "${NYANJIT_VMEM_KB:-24000000}"
bound=(taskset -c "${NYANJIT_CPUS:-10-19}" timeout -k 10 "${NYANJIT_TIMEOUT:-900}")
if [ -z "$runner" ]; then
	exec "${bound[@]}" "$binary" "$@"
fi
for need in "$qbin/$runner" "$sysroot"; do
	[ -e "$need" ] || { echo "run.sh: missing $need (set NYANJIT_QEMU_BIN or NYANJIT_SYSROOT)" >&2; exit 2; }
done
export QEMU_LD_PREFIX=$sysroot QEMU_CPU=${QEMU_CPU:-$cpu}
exec "${bound[@]}" "$qbin/$runner" "$binary" "$@"
