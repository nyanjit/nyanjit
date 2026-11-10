package i386

// Spelling spans keep the view tables free of GC pointers and init allocations.
type spellingSpan struct {
	start uint16
	size  uint8
}

const registerSpellingText = "RAXRCXRDXRBXRSPRBPRSIRDIR8R9R10R11R12R13R14R15EAXECXEDXEBXESPEBPESIEDIR8DR9DR10DR11DR12D" +
	"R13DR14DR15DAXCXDXBXSPBPSIDIR8WR9WR10WR11WR12WR13WR14WR15WALCLDLBLSPLBPLSILDILR8BR9BR10B" +
	"R11BR12BR13BR14BR15BAHCHDHBHxmm0xmm1xmm2xmm3xmm4xmm5xmm6xmm7xmm8xmm9xmm10xmm11xmm12xmm13" +
	"xmm14xmm15ST(0)ST(1)ST(2)ST(3)ST(4)ST(5)ST(6)ST(7)"

const (
	spellingGP64  = 0
	spellingGP32  = 16
	spellingGP16  = 32
	spellingGP8   = 48
	spellingHigh8 = 64
	spellingXMM   = 68
	spellingST    = 84
)

var registerSpellings = [...]spellingSpan{
	// GP64
	{0, 3}, {3, 3}, {6, 3}, {9, 3},
	{12, 3}, {15, 3}, {18, 3}, {21, 3},
	{24, 2}, {26, 2}, {28, 3}, {31, 3},
	{34, 3}, {37, 3}, {40, 3}, {43, 3},
	// GP32
	{46, 3}, {49, 3}, {52, 3}, {55, 3},
	{58, 3}, {61, 3}, {64, 3}, {67, 3},
	{70, 3}, {73, 3}, {76, 4}, {80, 4},
	{84, 4}, {88, 4}, {92, 4}, {96, 4},
	// GP16
	{100, 2}, {102, 2}, {104, 2}, {106, 2},
	{108, 2}, {110, 2}, {112, 2}, {114, 2},
	{116, 3}, {119, 3}, {122, 4}, {126, 4},
	{130, 4}, {134, 4}, {138, 4}, {142, 4},
	// GP8
	{146, 2}, {148, 2}, {150, 2}, {152, 2},
	{154, 3}, {157, 3}, {160, 3}, {163, 3},
	{166, 3}, {169, 3}, {172, 4}, {176, 4},
	{180, 4}, {184, 4}, {188, 4}, {192, 4},
	// High8
	{196, 2}, {198, 2}, {200, 2}, {202, 2},
	// XMM
	{204, 4}, {208, 4}, {212, 4}, {216, 4},
	{220, 4}, {224, 4}, {228, 4}, {232, 4},
	{236, 4}, {240, 4}, {244, 5}, {249, 5},
	{254, 5}, {259, 5}, {264, 5}, {269, 5},
	// ST
	{274, 5}, {279, 5}, {284, 5}, {289, 5},
	{294, 5}, {299, 5}, {304, 5}, {309, 5},
}

func (s spellingSpan) text() string {
	return registerSpellingText[int(s.start) : int(s.start)+int(s.size)]
}
