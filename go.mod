module github.com/nyanjit/nyanjit

go 1.26.0

require (
	github.com/nyanjit/nyanjit/backend v0.0.0
	golang.org/x/arch v0.32.0
)

require golang.org/x/sys v0.31.0 // indirect

// The toolkit module lives in this repository and is unpublished.
replace github.com/nyanjit/nyanjit/backend => ./backend
