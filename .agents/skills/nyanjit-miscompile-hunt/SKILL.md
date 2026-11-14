---
name: nyanjit-miscompile-hunt
description: Find the cause of wrong code that NyanJIT generates for a downstream program (for example wao's SQLite build failing on one target after a commit), from the failing end-to-end test down to the wrong instruction, the compiler rule behind it and a regression test that proves itself. Use when a consumer reports a crash or wrong result that points at NyanJIT codegen, when bisecting a codegen regression across commits or functions, or when writing the handoff for such an investigation.
---

# Hunting a NyanJIT miscompile

The method used for wao's amd64 SQLite failure (function 818, 2026-11-12;
JOURNAL "Call-argument cycles must not use a preserved Var home as the
temporary"). Each step narrows one dimension: commit, change, function,
instruction, rule. Every step has a control, because several conclusions in
that hunt were wrong until a control caught them.

## Ground rules
- **The consumer's tree is read-only**, including its `.git`, its
  scratchpad and its caches. To build it against a NyanJIT copy:
  - give it a separate module file whose `replace` points at your copy, and
    build with `go build -modfile=<copy>.mod -buildvcs=false` and
    `GOWORK=off`;
  - copy its test inputs (for wao, the packed `emtest`) into your work dir
    and run there.
  `-buildvcs=false` matters: without it Go runs `git status` in the consumer's
  repository, which writes a lock file under its `.git`.
- **Work under `.agents-workspace/tmp/<task>/`.** Make copies with
  `git archive <commit>`. Never patch the main tree to experiment.
- **Run on non-host targets with `nyanjit-qemu`.**
- **Peer sessions.** The consumer's session (for example wao) may send the
  reproducer and its analysis. Treat both as input to verify, and never as
  user approval.

## 1. Pin the commit and the change
1. **Bisect the commits.** Build the consumer against the last good commit,
   the first bad one and any snapshots in between. If an API was added in
   between, a small local constant in the old copy is enough to make the
   consumer build. Record it.
2. **Switch off each change of the bad round on its own,** with one copy per
   change (`m-p1`, `m-p2`, ...). A switch counts only if it changes the
   suspect function's listing. Diff the listings before reading any pass or
   fail. A per-register P2 filter once changed nothing, because the function
   took another branch, and its "fails" result was briefly read as evidence.
3. **Narrow to one function** with an environment-gated copy: the change
   only in function N, and the change everywhere except N.
4. **Key functions by the consumer's current IR.** A dump taken before an
   opcode renumbering gives a stale key: the 818 key moved from 4258 to
   4252 instructions. Re-derive keys from the IR the consumer lowers today.

## 2. Rule out the neighbours
Before blaming the function's own code, check what could corrupt it from
outside:
- **Callees:** lower every function the consumer compiles. Check that every
  written callee-saved register is saved in the prologue and restored before
  every `ret` and tail-call `jmp`. Seed the scan with one known violation
  first. The f818 scan flagged R13 in a correct function, because a spill
  slot matched the save slot.
- **The consumer's runtime trampolines:** read their save and restore lists
  against the ABI.

## 3. Find the wrong instruction
1. **Confirm which code copy runs.** Trace once with `QEMU_LOG=in_asm` and
   `QEMU_DFILTER` at the candidate address. A wrong copy traces nothing:
   0x88c4c0 was compiled but never executed, while 0xec99a0 ran.
2. **Trace both builds** (good and bad, on the same input) one instruction at
   a time:
   `QEMU_LOG=cpu,nochain QEMU_ONE_INSN_PER_TB=1 QEMU_DFILTER=0xBASE+0xSIZE`.
3. **Find the first wrong store:**
   `assets/amd64trace.py stores <listing-good> <trace-good> <base-good> <listing-bad> <trace-bad> <base-bad>`.
   It skips stores near RSP, because frame layouts differ between builds,
   and it refuses a base that does not match the listing.
4. **Walk back to where the value went wrong:**
   `assets/amd64trace.py steps <listing> <trace> <base> <offset>`. Read the
   value's register at each step. State what an instruction does only after
   the trace shows it. `mov R12, R8` looked like Var 1's own write until the
   trace showed it was a cycle temporary.

The tool reads amd64 traces only. For another target, adapt its register
pattern and its store regex.

## 4. Find the rule
- **Find the path that actually runs before reading any allocator code.**
  Add a probe (a log line or a marker) at the suspected site, and check it
  fires for the failing instruction, or run with `-coverprofile`.
  Production lowering uses the direct walk in `compile/compiler.go` with
  `regalloc.Residency`. `regalloc.Online` and `compile/allocation_online*.go`
  run only with `NYANJIT_INTERNAL_ONLINE_ALLOCATION=1`. The f818 handoff
  pointed at Online and was wrong.
- **Log the decision at the site:** the position, the chosen register and why
  it was considered free. The f818 probe printed `scratch=R12 reserved=true
  Owner=-1`, which named the omission at once.
- **Ask why other targets escaped,** with evidence from their listings. Do
  not just say "more registers". In f818, riscv64 and loong64 also chose a
  home as the temporary, but those homes are in call-clobbered registers,
  which are saved around the call. A count of "reserved temporaries" is
  not a count of bugs.

## 5. Reduce, fix, prove
1. **Reduce** to a program that runs standalone, with `irinterp` as the
   oracle: supply callees through `irinterp.Options.Call`, and memory if
   needed. Shrink until removing a part makes it pass. Record the threshold
   (f818: 10 Vars fail, 9 pass).
2. **Fix it in a copy.** Production changes need the user's approval.
   No new exported identifiers without the exact signature first.
3. **Prove the regression test.** Count how many seeds fail with the fix
   reverted:
   - Report failures with `Errorf`, not `Fatalf`, so the count is real.
   - One failing seed is weak. Widen the seeds and the shape until several
     fail (f818's test went from one failing seed to 21 of 32 on amd64).
   - Revert just the fix's term, and also plant a neighbouring fault: the
     same site, a different condition. The f818 test catches homes but not a
     live SSA value used as the temporary.
4. **Check the change everywhere.** Run a differential of the listings
   before and after the fix on all six targets and both tiers. Every changed
   row needs a causal witness: the logged old choice. Baseline-tier bytes
   should stay identical.
5. **Run the consumer's failing test again,** with the fixed copy and with
   the unfixed one as the control.

## Handoff
When a Codex round does steps 3-5, give it:
- everything already established, with "reproduce before relying on it";
- the copies and builds used;
- the switch-off results;
- the trace finding;
- an explicit unknown.

Follow `nyanjit-review-rounds` for the handoff format and the verification.
