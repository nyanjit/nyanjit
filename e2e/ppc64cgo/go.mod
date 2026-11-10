module github.com/moriyoshi/nyanjit/e2e/ppc64cgo

go 1.26.0

require (
	github.com/moriyoshi/nyanjit v0.0.0
	github.com/moriyoshi/nyanjit/backend v0.0.0
)

require (
	github.com/ebitengine/purego v0.12.0-alpha.2 // indirect
	golang.org/x/sys v0.31.0 // indirect
)

replace (
	github.com/moriyoshi/nyanjit => ../..
	github.com/moriyoshi/nyanjit/backend => ../../backend
)
