module github.com/nyanjit/nyanjit/examples/snake_termbox

go 1.26.0

require (
	github.com/nyanjit/nyanjit v0.0.0
	github.com/nyanjit/nyanjit/backend v0.0.0
	github.com/nsf/termbox-go v1.1.2
)

require (
	github.com/clipperhouse/uax29/v2 v2.2.0 // indirect
	github.com/ebitengine/purego v0.12.0-alpha.2 // indirect
	github.com/mattn/go-runewidth v0.0.19 // indirect
	golang.org/x/sys v0.31.0 // indirect
)

replace (
	github.com/nyanjit/nyanjit => ../..
	github.com/nyanjit/nyanjit/backend => ../../backend
)
