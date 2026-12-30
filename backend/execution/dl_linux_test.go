//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package execution

import (
	"bufio"
	"debug/elf"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
)

// dlOpen, dlSym and dlClose reach the C library's dlopen, dlsym and dlclose
// without a dynamic-loading package: the three are found in the shared
// objects mapped into this process (through /proc/self/maps and the ELF
// dynamic symbol tables, default symbol versions) and called with
// CallForeign. This works with and without cgo, and under QEMU
// user mode.

const (
	dlRTLDNow   = 2
	dlRTLDLocal = 0
)

var dlTable struct {
	once              sync.Once
	open, sym, close_ uintptr
	err               error
}

// dlFind finds a C library function for the callback tests.
func dlFind(name string) (uintptr, error) { return dlMappedSymbol(name) }

// dlMappedSymbol finds the default-version definition of name in the shared
// objects mapped into this process.
func dlMappedSymbol(name string) (uintptr, error) {
	f, err := os.Open("/proc/self/maps")
	if err != nil {
		return 0, err
	}
	defer f.Close()
	bases := map[string]uint64{}
	var order []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 6 || !strings.HasPrefix(fields[5], "/") || fields[2] != "00000000" {
			continue
		}
		start, _, _ := strings.Cut(fields[0], "-")
		a, err := strconv.ParseUint(start, 16, 64)
		if err != nil {
			continue
		}
		if _, ok := bases[fields[5]]; !ok {
			bases[fields[5]] = a
			order = append(order, fields[5])
		}
	}
	for _, path := range order {
		file, err := elf.Open(path)
		if err != nil {
			continue
		}
		var bias uint64
		found := false
		if file.Type == elf.ET_DYN {
			for _, p := range file.Progs {
				if p.Type == elf.PT_LOAD {
					bias, found = bases[path]-(p.Vaddr&^0xfff), true
					break
				}
			}
		}
		if !found {
			file.Close()
			continue
		}
		syms, _ := file.DynamicSymbols()
		file.Close()
		for _, s := range syms {
			if s.Name == name && s.Section != elf.SHN_UNDEF && elf.ST_TYPE(s.Info) == elf.STT_FUNC &&
				!(s.HasVersion && s.VersionIndex.IsHidden()) {
				return uintptr(bias + s.Value), nil
			}
		}
	}
	return 0, fmt.Errorf("symbol %s not found in the mapped shared objects", name)
}

func dlInit() error {
	dlTable.once.Do(func() {
		for _, s := range []struct {
			name string
			dst  *uintptr
		}{{"dlopen", &dlTable.open}, {"dlsym", &dlTable.sym}, {"dlclose", &dlTable.close_}} {
			if *s.dst, dlTable.err = dlMappedSymbol(s.name); dlTable.err != nil {
				return
			}
		}
	})
	return dlTable.err
}

func dlOpen(name string) (uintptr, error) {
	if err := dlInit(); err != nil {
		return 0, err
	}
	path := append([]byte(name), 0)
	h := CallForeign(dlTable.open, Words(&path[0], uintptr(dlRTLDNow|dlRTLDLocal)))
	if h == 0 {
		return 0, fmt.Errorf("dlopen %s failed", name)
	}
	return h, nil
}

func dlSym(handle uintptr, name string) (uintptr, error) {
	if err := dlInit(); err != nil {
		return 0, err
	}
	sym := append([]byte(name), 0)
	a := CallForeign(dlTable.sym, Words(handle, &sym[0]))
	if a == 0 {
		return 0, fmt.Errorf("dlsym %s failed", name)
	}
	return a, nil
}

func dlClose(handle uintptr) {
	if dlInit() == nil {
		CallForeign(dlTable.close_, []uintptr{handle})
	}
}
