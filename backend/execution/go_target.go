package execution

import (
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/goregister"
)

// GoCallTarget is a fixed CallGo destination. Symbol is resolved at Bind; an
// empty Symbol uses Address. Hosts must supply ordinary splittable Go
// functions, never NOSPLIT forwarders into generated code. A generated entry
// is allowed only when it is the exact entry of a bound Go-ABI Code with a
// split prologue (every ContextGoManaged function has one), which then keeps
// its Finalizers for the caller; interior PCs and other generated code are
// forbidden. Raw-code constructors must describe their outbound Go calls
// accurately.
type GoCallTarget struct {
	Address uint64
	Symbol  string
}

// splitShare counts the references to a published split Code, or to the
// Codes of one BindGroup: the Code (each member) and every Code bound to
// call it. When the last reference ends, the Codes' own Finalizers shares and
// the shares they hold of their generated callees are released, so a chain
// of generated calls keeps every callee's resources while any caller can
// still reach them. A group is one unit: its members may call each other.
type splitShare struct {
	mu       sync.Mutex
	refs     int
	owners   []listShare   // the Codes' own Finalizers shares
	retained []*splitShare // the generated callees' shares
}

// listShare is one Code's share of a Finalizers list.
type listShare struct {
	owner *finalizerOwner
	list  backend.Finalizers
}

// newSplitShare returns a share with refs references.
func newSplitShare(refs int) *splitShare { return &splitShare{refs: refs} }

// acquire takes a reference, unless the share has ended.
func (s *splitShare) acquire() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refs == 0 {
		return false
	}
	s.refs++
	return true
}

// release ends a reference. The last one releases the Codes' Finalizers
// shares and their callees' shares, and drops them, so that the registry,
// which keeps the share, keeps no Finalizers alive.
func (s *splitShare) release() {
	s.mu.Lock()
	s.refs--
	if s.refs != 0 {
		s.mu.Unlock()
		return
	}
	owners, retained := s.owners, s.retained
	s.owners, s.retained = nil, nil
	s.mu.Unlock()
	for _, o := range owners {
		o.owner.release(o.list)
	}
	releaseRetained(retained)
}

// splitEntry is a bound Go-ABI entry with a split prologue, a generated
// CallGo target: its share and its signature (callSignature).
type splitEntry struct {
	share     *splitShare
	signature []uint64
	// goABI reports a Go-ABI entry, the only kind a CallGo may target. The
	// registry also lists C-ABI split entries, which the raw call helpers
	// refuse (refuseSplitEntry).
	goABI bool
}

// callSignature encodes what a Go call and its generated callee must agree
// on, exactly as compile's goCallSignature does: a header word with the
// parameter and result word counts (bits 0-7 and 8-15) and bit 16 set when
// a WordPointer parameter of the callee is live across a call
// (pointerLive), which a generated caller cannot root; then four bits per
// word of sig, its parameters and then its results, sixteen to a uint64,
// each the word's kind in its low two bits and its width above them (8, 16,
// 32 and 64 bits as 0 to 3). Compile passes each call site's signature
// (goCallSignaturePrefix); Bind compares it with the callee's, kinds and
// widths included.
func callSignature(sig abi.Signature, pointerLive bool) []uint64 {
	header := uint64(len(sig.Params))&0xff | uint64(len(sig.Results))&0xff<<8
	if pointerLive {
		header |= 1 << 16
	}
	n := len(sig.Params) + len(sig.Results)
	encoded := make([]uint64, 1+(n+15)/16)
	encoded[0] = header
	k := 0
	for _, words := range [2][]abi.Word{sig.Params, sig.Results} {
		for _, w := range words {
			width := uint64(0)
			switch w.Bits {
			case 16:
				width = 1
			case 32:
				width = 2
			case 64:
				width = 3
			}
			encoded[1+k/16] |= (uint64(w.Kind)&3 | width<<2) << (4 * (k % 16))
			k++
		}
	}
	return encoded
}

// entrySignature is the signature of an entry with options: an empty
// Results is one 64-bit WordUnsigned word, as a call without a Signature
// expects.
func entrySignature(options CodeOptions) []uint64 {
	sig := options.Signature
	if len(sig.Results) == 0 {
		sig.Results = []abi.Word{{Bits: 64}}
	}
	return callSignature(sig, options.pointerLive)
}

// goCallSignaturePrefix begins the names of the bindings by which compile's
// symbol resolver passes the signatures of a template's Go call sites to
// Bind: goCallSignaturePrefix + "<k>.<n>.<w>" is word w of the n-th
// signature with which the template may call its k-th GoCallTarget, and
// goCallPointerLive marks an entry whose WordPointer parameter is live
// across a call (callSignature). Bind removes them before linking, and
// rejects such names among the caller's bindings.
const goCallSignaturePrefix = "nyanjit.gocall."

// goCallPointerLive is the reserved binding that marks an entry whose
// WordPointer parameter is live across a call: a Go caller roots it, a
// generated one cannot, so Bind refuses the entry as a CallGo target.
const goCallPointerLive = goCallSignaturePrefix + "live"

// takeCallSignatures removes the call-site signatures from resolved, which
// the resolver returned for given, and returns them by GoCallTarget index,
// and whether resolved marks the entry's pointer parameter live across a
// call (goCallPointerLive).
func takeCallSignatures(given, resolved map[string]uint64, targets int) (map[string]uint64, [][][]uint64, bool, error) {
	reserved := false
	for name := range resolved {
		if strings.HasPrefix(name, goCallSignaturePrefix) {
			reserved = true
			if _, forged := given[name]; forged {
				return nil, nil, false, fmt.Errorf("binding %q uses a reserved name: %w", name, backend.ErrInvalidFunction)
			}
		}
	}
	if !reserved {
		for name := range given {
			if strings.HasPrefix(name, goCallSignaturePrefix) {
				return nil, nil, false, fmt.Errorf("binding %q uses a reserved name: %w", name, backend.ErrInvalidFunction)
			}
		}
		return resolved, nil, false, nil
	}
	type word struct{ k, n, w int }
	var words []word
	var values []uint64
	out := make(map[string]uint64, len(resolved))
	live := false
	for name, value := range resolved {
		rest, ok := strings.CutPrefix(name, goCallSignaturePrefix)
		if !ok {
			out[name] = value
			continue
		}
		if name == goCallPointerLive {
			live = value != 0
			continue
		}
		parts := strings.Split(rest, ".")
		if len(parts) != 3 {
			return nil, nil, false, fmt.Errorf("call signature %q: %w", name, backend.ErrInvalidFunction)
		}
		var at [3]int
		for i, part := range parts {
			v, err := strconv.Atoi(part)
			if err != nil || v < 0 || v > 1<<16 {
				return nil, nil, false, fmt.Errorf("call signature %q: %w", name, backend.ErrInvalidFunction)
			}
			at[i] = v
		}
		if at[0] >= targets {
			return nil, nil, false, fmt.Errorf("call signature %q: %w", name, backend.ErrInvalidFunction)
		}
		words = append(words, word{at[0], at[1], at[2]})
		values = append(values, value)
	}
	if len(words) == 0 {
		return out, nil, live, nil
	}
	signatures := make([][][]uint64, targets)
	for i, w := range words {
		list := &signatures[w.k]
		for len(*list) <= w.n {
			*list = append(*list, nil)
		}
		sig := &(*list)[w.n]
		for len(*sig) <= w.w {
			*sig = append(*sig, 0)
		}
		(*sig)[w.w] = values[i]
	}
	// Every signature has its header and the words it counts.
	for _, list := range signatures {
		for _, sig := range list {
			if len(sig) == 0 || len(sig) != 1+(int(sig[0]&0xff+sig[0]>>8&0xff)+15)/16 {
				return nil, nil, false, fmt.Errorf("call signature words %v: %w", sig, backend.ErrInvalidFunction)
			}
		}
	}
	return out, signatures, live, nil
}

// splitEntries maps the entry PCs of bound split Codes, of either ABI, to their
// shares and signatures. Their mappings are registered, so they are never
// unmapped and an entry never goes stale; a share whose Finalizers have run
// holds none and refuses new callers.
var splitEntries struct {
	sync.Mutex
	m map[uintptr]splitEntry
}

// splitEntryCount is the number of entries in splitEntries, which lets the
// raw call helpers skip the lookup while there are none.
var splitEntryCount atomic.Int64

func addSplitEntry(pc uintptr, entry splitEntry) {
	splitEntries.Lock()
	defer splitEntries.Unlock()
	if splitEntries.m == nil {
		splitEntries.m = make(map[uintptr]splitEntry)
	}
	splitEntries.m[pc] = entry
	splitEntryCount.Store(int64(len(splitEntries.m)))
}

// refuseSplitEntry panics when address is a split entry: the raw call
// helpers' trampolines have no spill area for its slow path, which would
// overwrite their return address with the arguments.
func refuseSplitEntry(address uintptr) {
	if splitEntryCount.Load() == 0 {
		return
	}
	if _, ok := lookupSplitEntry(address); ok {
		panic(fmt.Errorf("execution: %#x is a bound Go-managed entry; call it through its Code: %w", address, ErrInvalidCodeOptions))
	}
}

func lookupSplitEntry(pc uintptr) (splitEntry, bool) {
	splitEntries.Lock()
	defer splitEntries.Unlock()
	entry, ok := splitEntries.m[pc]
	return entry, ok
}

// validateGoCallTarget checks a CallGo target: an ordinary Go function entry,
// or the entry of a split Go-ABI generated function, from members (the other
// members of a BindGroup) or bound earlier. generated reports the latter.
// signatures are the call sites' signatures for the target, which a
// generated target must match, each of them.
func validateGoCallTarget(address uint64, members map[uintptr]splitEntry, signatures [][]uint64) (entry splitEntry, generated bool, err error) {
	pc := uintptr(address)
	if uint64(pc) == address && pc != 0 {
		entry, ok := members[pc]
		if !ok {
			entry, ok = lookupSplitEntry(pc)
		}
		if ok && !entry.goABI {
			return splitEntry{}, false, fmt.Errorf("CallGo target %#x is a C-ABI generated entry: %w", address, backend.ErrInvalidFunction)
		}
		if ok {
			if len(signatures) == 0 {
				return splitEntry{}, false, fmt.Errorf("CallGo target %#x is generated, and the call's signature is unknown: %w", address, backend.ErrInvalidFunction)
			}
			if len(entry.signature) != 0 && entry.signature[0]&(1<<16) != 0 {
				return splitEntry{}, false, fmt.Errorf("CallGo target %#x keeps a pointer parameter live across a call, which a generated caller cannot root: %w", address, backend.ErrInvalidFunction)
			}
			for _, signature := range signatures {
				if !slices.Equal(signature, entry.signature) {
					return splitEntry{}, false, fmt.Errorf("CallGo target %#x: call signature %#x, entry signature %#x: %w", address, signature, entry.signature, backend.ErrInvalidFunction)
				}
			}
			return entry, true, nil
		}
	}
	f := runtime.FuncForPC(pc)
	if uint64(pc) != address || pc == 0 || f == nil || f.Entry() != pc || goregister.IsRegisteredPC(pc) || goCallTrampoline(f.Name()) {
		return splitEntry{}, false, fmt.Errorf("CallGo target %#x must be an ordinary Go function entry or a split generated Go entry: %w", address, backend.ErrInvalidFunction)
	}
	return splitEntry{}, false, nil
}

// Entry identity cannot prove that arbitrary host code is splittable. Reject
// known ABI/runtime bridges, and leave ordinary host targets under the explicit
// splittable-function contract. Names here come from runtime function metadata,
// not caller-provided symbols or generated frame names. Every function of this
// package is rejected: its call helpers, such as Call, CallForeign and
// (*Code).Call, would reach an address chosen at run time, and the others map
// and unmap code.
// Keep rejecting purego trampolines when a host links its own provider.
func goCallTrampoline(name string) bool {
	for _, prefix := range []string{
		"runtime.morestack", "runtime.asmcgocall", "runtime.cgocallback", "runtime.systemstack", "runtime.reflectcall",
		"reflect.makeFuncStub", "reflect.methodValueCall", "callbackasm", "github.com/ebitengine/purego.",
		"github.com/nyanjit/nyanjit/backend/execution.",
	} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	// reflect's fixed-size assembly call helpers also invoke arbitrary code
	// without adding a Go stack-growth boundary.
	if suffix, ok := strings.CutPrefix(name, "runtime.call"); ok {
		suffix = strings.TrimSuffix(suffix, ".abi0")
		if suffix == "Ret" {
			return true
		}
		if len(suffix) > 0 && suffix[0] >= '0' && suffix[0] <= '9' {
			return true
		}
	}
	return name == "runtime.mcall" || name == "runtime.gogo"
}
