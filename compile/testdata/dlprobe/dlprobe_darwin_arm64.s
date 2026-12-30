#include "textflag.h"

TEXT dlsym<>(SB),NOSPLIT|NOFRAME,$0
	JMP	nj_dlprobe_dlsym(SB)
GLOBL ·Dlsym(SB), NOPTR|RODATA, $8
DATA ·Dlsym(SB)/8, $dlsym<>(SB)
