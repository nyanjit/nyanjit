# Listing and equivalence harness

These files are review-only tests for `compile/scenariofuzz`. Copy them into a
scratch tree's `compile/scenariofuzz/`; never copy them into the main tree.
They use that package's corpus loader and scenario shapes.

- `zz_listing_test.go` (`TestZZListing`) writes one row per target, tier,
  program and configuration: a hash of the listing, or the error.
  - Programs: `workload.All()` (full size and a quarter), every irconform case,
    the legacy generator presets, the scenario shapes, and the external corpus
    when `CORPUS_FILE` is set.
  - Configurations: six (`nat/C/Plat`, `nat/C/Plat/Harden`, `gm/Go/Plat`,
    `ext/C/Plat`, `ext/Go/Plat`, `ext/C/NoUse`).
  - Environment: `ZZLISTOUT` (output file), `ZZLISTARCH` (comma list of
    targets), `ZZLISTGEN=a:b` (legacy seeds), `ZZLISTSHAPES` (comma list of
    scenario shapes; defaults are read from the tree's `runScenarioTests`
    shape list, and explicit selections must be in that list), `ZZLISTONLY` (name prefix), and
    `ZZLISTDUMP`/`ZZLISTDUMPOUT` (write one row's listing).
  - Hardened rows are repeatable: each row seeds the global random source
    (`cryptotest.SetGlobalRandom`) from a hash of its key, so the hardening
    constants are the same in every run and every tree.
- `legacy_gen_test.go` is the seven-preset execution generator from the
  2026-11-10 review, and `exec_linux_test.go` its execution and ABI helpers
  (`ZZSEEDS`, `ZZINPUTS`, `ZZPRESETS`, `ZZLOG`, `ZZMANAGED`, `ZZBASE`,
  `ZZFOREIGN`).

## Equivalence check for planted faults

1. Make the base tree and one tree per fault, all with these files copied in.
2. Run `TestZZListing` twice on the base tree, so you can tell which rows vary
   between runs, and drop those rows. Hardened rows are seeded per row and
   stay in the comparison.
3. A null fault (a patch that changes nothing) must change 0 rows. Corrupt one
   row on purpose to show the comparison can fail.
4. A fault that changes no rows is equivalent in that scope: drop or replace
   it. See `../../references/planted-faults.md`.

The checker sweep is `TestAllocationCheckerSweep` in `compile/scenariofuzz`
(tag `nyanjit_alloc_check`, `NYANJIT_CHECKER_SWEEP=1`); it needs no files from
here. Bound every run as the skill says, with a private `GOCACHE` and
`-buildvcs=false`.
