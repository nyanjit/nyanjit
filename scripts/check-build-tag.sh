#!/bin/sh
# Run from the same module and with the same target as the tagged job.
# Usage: sh scripts/check-build-tag.sh nyanjit_scratch_poison ./compile scratch_poison.go
set -eu
if [ "$#" != 3 ]; then
    echo "usage: $0 tag package file.go" >&2
    exit 2
fi
tag=$1
package=$2
file=$3
case "$tag" in
    ''|*[!a-zA-Z0-9_]*) echo "expected one build tag, got '$tag'" >&2; exit 2 ;;
esac

# Go silently accepts unknown tags. Require a specific production file to
# enter the build, compared with the same target without explicit tags.
files() {
    go list -tags="$1" -f '{{range .GoFiles}}{{println .}}{{end}}' "$package"
}
plain=$(files '')
tagged=$(files "$tag")
if ! printf '%s\n' "$tagged" | grep -Fxq -- "$file"; then
    echo "-tags=$tag did not select $package/$file" >&2
    exit 1
fi
if printf '%s\n' "$plain" | grep -Fxq -- "$file"; then
    echo "$package/$file is already selected without -tags=$tag" >&2
    exit 1
fi
