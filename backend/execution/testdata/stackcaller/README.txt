Sources of stackCallerCode (callback_caller_linux_*_test.go): the C-ABI
function stackCaller(c *stackCall) for each target, written in Go assembly.
Regenerate: for each GOARCH, CGO_ENABLED=0 GOWORK=off go build -o bin-$GOARCH .
here, then copy the bytes of the symbol main.stackCaller.abi0 (or main.stackCaller
on 386) from the binary's .text. The block layout (stackCall in main.go) must
equal the one in callback_linux_test.go.
