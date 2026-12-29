# Integration tests

Tests that drive NyanJIT through the root package's API but check what it
generates or how generated code behaves with the Go runtime: code
generation regressions, cross-block values, tail calls, checkpoints, fault
tables, asynchronous preemption, the write barrier, and the repository's
Go-release gate. They live here so the root directory holds the root
package's code and the tests of that code: the `Builder` facade, its
deferred errors, `NewBuilderFor`, labels and Vars.

The directory has test files only, so it adds no importable package. Run
it with `go test ./test/`; the write-barrier tests need
`-tags nyanjit_go_write_barrier`, and the fault tests also run under
`-tags nyanjit_alloc_check`.
