package scenariofuzz

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

func scenarioSeedRange(name string, from, to int64) (int64, int64) {
	text := os.Getenv(name)
	if text == "" {
		return from, to
	}
	a, b, ok := strings.Cut(text, ":")
	if !ok {
		panic(fmt.Sprintf("%s must be start:end", name))
	}
	lo, err := strconv.ParseInt(a, 10, 64)
	if err != nil {
		panic(err)
	}
	hi, err := strconv.ParseInt(b, 10, 64)
	if err != nil || lo < 0 || hi < lo {
		panic(fmt.Sprintf("invalid %s range %q", name, text))
	}
	return lo, hi
}
