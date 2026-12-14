#!/bin/sh
# usage: setup-diff.sh <workdir> <pre-tree> <post-tree>
# Copies both trees into <workdir>/{pre,post}, drops the reviewer harness into
# compile/varfuzz of each, and builds the test binaries into <workdir>/bin:
#   pre-varfuzz.test post-varfuzz.test poison-varfuzz.test (+ -race variants)
# The harness must be identical in pre and post; adapt it only where an API
# change forces it, and make the same edit on both sides.
set -e
D=$1; PRE=$2; POST=$3
H=$(cd "$(dirname "$0")/../harness" && pwd)
mkdir -p $D/bin $D/out
for t in pre post; do
  src=$PRE; [ $t = post ] && src=$POST
  rm -rf $D/$t; cp -a $src $D/$t
  cp $H/*_test.go $D/$t/compile/varfuzz/
done
export GOCACHE=$D/gocache GOTOOLCHAIN=local GOWORK=off GOFLAGS=-mod=mod
# This script also runs against older snapshots without scripts/check-build-tag.sh.
poison=nyanjit_scratch_poison
files=$(cd "$D/post/compile/varfuzz" && go list -tags "$poison" -f '{{range .GoFiles}}{{println .}}{{end}}' ..)
if ! printf '%s\n' "$files" | grep -Fxq scratch_poison.go; then
  echo "-tags=$poison did not select compile/scratch_poison.go" >&2
  exit 1
fi
(cd $D/pre/compile/varfuzz && go test -c -o $D/bin/pre-varfuzz.test .)
(cd $D/post/compile/varfuzz && go test -c -o $D/bin/post-varfuzz.test . \
  && go test -c -tags "$poison" -o $D/bin/poison-varfuzz.test . \
  && go test -c -race -o $D/bin/post-varfuzz-race.test . \
  && go test -c -race -tags "$poison" -o $D/bin/poison-varfuzz-race.test .)
echo SETUPDONE
