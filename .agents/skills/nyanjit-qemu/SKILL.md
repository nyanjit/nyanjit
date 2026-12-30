---
name: nyanjit-qemu
description: Run NyanJIT test binaries for amd64, 386, riscv64, loong64 and ppc64le under QEMU user mode on the arm64 host (and arm64 natively), with the right runner, sysroot, CPU model and bounds. Use whenever a NyanJIT check, regression test, gate or reproduction must run on a non-host target without Docker.
---

# Running NyanJIT binaries under QEMU

`run.sh ARCH BINARY [ARGS...]` (next to this file) runs a Linux test binary
built with `GOARCH=ARCH`:
- `arm64` natively;
- `amd64`, `386`, `riscv64`, `loong64` and `ppc64le` under QEMU user mode,
  with the matching sysroot as `QEMU_LD_PREFIX`.

It applies `ulimit -c 0`, `ulimit -v`, `taskset` and one `timeout`, and
exits with the binary's status (124 on timeout).

```sh
GOARCH=amd64 go test -c -o x/compile-amd64.test ./compile/
.agents/skills/nyanjit-qemu/run.sh amd64 x/compile-amd64.test -test.run 'TestCallCycle' -test.v
QEMU_CPU=power8 NYANJIT_CPUS=14-19 .agents/skills/nyanjit-qemu/run.sh ppc64le x/compile-ppc64le.test
```

## Settings
- `NYANJIT_CPUS`: CPU list, default `10-19`. Choose CPUs that no other job
  or benchmark uses: benchmarks time on CPU 5, with 6-9 kept quiet.
- `NYANJIT_TIMEOUT`: seconds, default 900.
- `NYANJIT_VMEM_KB`: default 24000000.
- `QEMU_CPU`: default `power10` for ppc64le and `max` elsewhere. Gates run
  ppc64le on both `power10` and `power8`.
- `QEMU_ONE_INSN_PER_TB=1`: one guest instruction per translation block,
  so signals (async preemption) land at any instruction rather than only at
  block starts; 3-10 times slower. Children started through binfmt inherit
  it.
- `NYANJIT_QEMU_BIN` and `NYANJIT_SYSROOT`: override the paths below.

## Where things are
- **QEMU 10 user binaries:**
  `.agents-workspace/tmp/review-staged-20261106/qemu10/usr/bin/`. The host's
  own `qemu-*`, where present, may be older.
- **Sysroots:**
  - `todo-continue-20261106/sysroot-amd64` and `sysroot-i386`;
  - `stream-flagmask-20261106/sysroot-riscv64`;
  - `todo-third-20261106/sysroot-loong64` and `sysroot-ppc64el`.

  All are under `.agents-workspace/tmp/`, which is scratch space: do not
  delete these directories, even when cleaning up the rest of it. If one is
  missing, `run.sh` says so; ask the user rather than downloading.
- **Where they came from** (rebuilt 2026-12-31, after a cleanup deleted them):
  - **QEMU:** Debian trixie's `qemu-user` 10.0.13 for arm64, with static
    binaries, extracted with `dpkg-deb -x` into `qemu10/`. The host's QEMU
    8.2.2 crashed inside QEMU on amd64 ("QEMU internal SIGSEGV").
  - **Sysroots:** each is Debian's `libc6` extracted the same way (trixie
    2.41 for amd64, i386, ppc64el and riscv64, and sid 2.44 for loong64),
    plus `lib` and `lib64` links to `usr/lib` and `usr/lib64`.
  - **Checks:** each package's SHA256 was compared with Debian's `Packages`
    index, fetched over HTTPS from deb.debian.org.

## Rules
- **One bound per job.** Do not wrap `run.sh` in another watchdog with the
  same limit. When an outer `timeout` killed the inner watchdog first, its
  QEMU process group ran on for 95 minutes. If you need an RSS watchdog
  (`bounded.py` in older work dirs), give the outer timeout a clearly larger
  limit.
- **Run long jobs detached** with a DONE marker; foreground sleep is blocked.
- **Check a refusal before skipping it.** riscv64 and loong64 refuse
  hardened control flow (`hardensControl()` in
  `compile/hardening_linux_test.go`). A test that skips `ErrUnsupported` must
  skip only where that refusal is expected.
- **Run every package with target-dependent tests in a gate,** not only
  `compile`: the root package (the fault handler and its real-fault tests),
  `compile/varfuzz` and `compile/scenariofuzz`. scenariofuzz's fault tests
  were the only ones that combined faulting accesses with vector
  legalization, and a gate that ran varfuzz alone missed a refusal on
  riscv64, loong64 and ppc64le (journal 2026-12-28, "Faulting narrow
  accesses survive vector legalization"). The review rounds' QEMU step
  (`nyanjit-review-rounds`, verification.md section 8) cross-builds every
  package.
- **Shard full suites.** For a whole compile test binary, shard by
  `-test.list` (see `review-staged-20261106/compiler-shards.py`) and run each
  shard with its own `run.sh` call.
- **Docker images.** The e2e-image variant used by review rounds is
  `nyanjit-review-rounds/assets/scripts/qemu-run-one.sh`. It needs Docker, so
  use `run.sh` when Docker is not allowed.
