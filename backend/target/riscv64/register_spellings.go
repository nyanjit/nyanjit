package riscv64

// Spelling spans keep the view tables free of GC pointers and init allocations.
type spellingSpan struct {
	start uint16
	size  uint8
}

const registerSpellingText = "x0x1x2x3x4x5x6x7x8x9x10x11x12x13x14x15x16x17x18x19x20x21x22x23x24x25x26x27x28x29x30x31f0" +
	"f1f2f3f4f5f6f7f8f9f10f11f12f13f14f15f16f17f18f19f20f21f22f23f24f25f26f27f28f29f30f31"

const (
	spellingX = 0
	spellingF = 32
)

var registerSpellings = [...]spellingSpan{
	// X
	{0, 2}, {2, 2}, {4, 2}, {6, 2},
	{8, 2}, {10, 2}, {12, 2}, {14, 2},
	{16, 2}, {18, 2}, {20, 3}, {23, 3},
	{26, 3}, {29, 3}, {32, 3}, {35, 3},
	{38, 3}, {41, 3}, {44, 3}, {47, 3},
	{50, 3}, {53, 3}, {56, 3}, {59, 3},
	{62, 3}, {65, 3}, {68, 3}, {71, 3},
	{74, 3}, {77, 3}, {80, 3}, {83, 3},
	// F
	{86, 2}, {88, 2}, {90, 2}, {92, 2},
	{94, 2}, {96, 2}, {98, 2}, {100, 2},
	{102, 2}, {104, 2}, {106, 3}, {109, 3},
	{112, 3}, {115, 3}, {118, 3}, {121, 3},
	{124, 3}, {127, 3}, {130, 3}, {133, 3},
	{136, 3}, {139, 3}, {142, 3}, {145, 3},
	{148, 3}, {151, 3}, {154, 3}, {157, 3},
	{160, 3}, {163, 3}, {166, 3}, {169, 3},
}

func (s spellingSpan) text() string {
	return registerSpellingText[int(s.start) : int(s.start)+int(s.size)]
}
