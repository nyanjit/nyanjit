//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"fmt"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/ir"
)

// TestAtomicOrderOperations runs acquire loads and release stores of each
// width at both tiers against memory, next to bytes they must not touch.
func TestAtomicOrderOperations(t *testing.T) {
	edges := []uint64{0, 1, 0x7f, 0x80, 0xff, 0x8000, 0xffff, 0x80000000, 0xffffffff, ^uint64(0), 0x0123456789abcdef}
	for _, tier := range atomicTiers {
		for _, w := range []uint8{8, 16, 32, 64} {
			for _, store := range []bool{false, true} {
				t.Run(fmt.Sprintf("tier%d/store=%v/%d", tier, store, w), func(t *testing.T) {
					code := atomicCompile(t, tier, func(b *n.Builder) {
						address, operand := b.ParamBits(ir.NativeWidth), b.ParamBits(w)
						if store {
							b.AtomicStoreOrder(address, operand, ir.MemoryOrderRelease)
							b.Return(b.Const(0))
							return
						}
						b.Return(b.CastUnsigned(b.AtomicLoadOrder(address, w, ir.MemoryOrderAcquire), 64))
					})
					defer code.Close()
					buffer := atomicBuffer(3)
					bytes := unsafe.Slice((*byte)(unsafe.Pointer(&buffer[0])), 24)
					size := int(w / 8)
					mask := uint64(1)<<w - 1
					if w == 64 {
						mask = ^uint64(0)
					}
					for offset := 8; offset < 16; offset += size {
						for k, initial := range edges {
							operand := edges[(k*7+3)%len(edges)] & mask
							for i := range bytes {
								bytes[i] = byte(0xa5 ^ i)
							}
							for i := 0; i < size; i++ {
								bytes[offset+i] = byte(initial >> (8 * i))
							}
							want := append([]byte(nil), bytes...)
							result := initial & mask
							if store {
								result = 0
								for i := 0; i < size; i++ {
									want[offset+i] = byte(operand >> (8 * i))
								}
							}
							lo, hi, err := code.CallPair(execution.Words(atomicNative(unsafe.Pointer(&bytes[offset])), atomicArgument(w, operand))...)
							if got := execution.Wide(lo, hi); err != nil || got != result || string(bytes) != string(want) {
								t.Fatalf("offset %d initial %#x operand %#x: got %#x, %v; memory % x, want %#x memory % x", offset, initial, operand, got, err, bytes, result, want)
							}
						}
					}
				})
			}
		}
	}
}

// TestAtomicOrderFences compiles the one-way fences between plain accesses
// at both tiers.
func TestAtomicOrderFences(t *testing.T) {
	for _, tier := range atomicTiers {
		code := atomicCompile(t, tier, func(b *n.Builder) {
			address := b.ParamBits(ir.NativeWidth)
			b.Store64(address, b.Const(7))
			b.FenceOrder(ir.MemoryOrderStoreStore)
			x := b.Load64(address)
			b.FenceOrder(ir.MemoryOrderAcquire)
			b.Return(b.Add(x, b.Load64(address)))
		})
		buffer := atomicBuffer(1)
		got, err := code.Call(execution.Words(atomicNative(unsafe.Pointer(&buffer[0])))...)
		code.Close()
		if err != nil || got != 14 || buffer[0] != 7 {
			t.Fatalf("tier %d: got %d, %v; memory %d", tier, got, err, buffer[0])
		}
	}
}

// TestAtomicOrderLitmusMessagePassing is the MP test with the one-way
// orders: a release store of the flag and an acquire load of it, and plain
// accesses with a store-store fence before the flag and an acquire fence
// after it. A reader that sees the flag must see the data. The plain variant,
// with no ordering at all, is reported to show what the harness observes.
func TestAtomicOrderLitmusMessagePassing(t *testing.T) {
	iterations := atomicIterations(t, 1000000, 20000)
	for _, tier := range atomicTiers {
		for _, variant := range []string{"release-acquire", "fences", "plain"} {
			writer := litmusThread(t, tier, func(b *n.Builder, data, flag, result n.Value) {
				b.Store64(data, b.Const(1))
				switch variant {
				case "release-acquire":
					b.AtomicStoreOrder(flag, b.Const(1), ir.MemoryOrderRelease)
				case "fences":
					b.FenceOrder(ir.MemoryOrderStoreStore)
					b.Store64(flag, b.Const(1))
				default:
					b.Store64(flag, b.Const(1))
				}
			})
			reader := litmusThread(t, tier, func(b *n.Builder, flag, data, result n.Value) {
				var seen n.Value
				switch variant {
				case "release-acquire":
					seen = b.AtomicLoadOrder(flag, 64, ir.MemoryOrderAcquire)
				case "fences":
					seen = b.Load64(flag)
					b.FenceOrder(ir.MemoryOrderAcquire)
				default:
					seen = b.Load64(flag)
				}
				b.Store64(result, b.Or(b.ShiftLeft(seen, 1), b.Load64(data)))
			})
			_, r1 := runLitmus(t, iterations, writer, reader)
			writer.Close()
			reader.Close()
			bad, seen := 0, 0
			for i := range iterations {
				if r1[i]&2 != 0 {
					seen++
					if r1[i]&1 == 0 {
						bad++
					}
				}
			}
			t.Logf("tier %d %s MP: flag seen in %d, without data in %d, of %d iterations", tier, variant, seen, bad, iterations)
			if bad != 0 && variant != "plain" {
				litmusForbidden(t, "tier %d %s: MP forbidden outcome (flag without data) in %d of %d iterations", tier, variant, bad, iterations)
			}
		}
	}
}
