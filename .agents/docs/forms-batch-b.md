# FORMS batch B (approved 2026-12-01): native forms for batch A and integer lanes

Operations that the four vector encoders still scalarize and wao uses: float
lanes, float and integer compares to masks, mask select and mask to vector,
saturating narrow, integer min/max, and shifts of 8-, 16- and 64-bit lanes on
arm64 and amd64. Every row is a `machine.OpVector` form (`Arith` = the IR
opcode, `Bits` = lane width, A destination, B and C sources). Sizes are the
expected byte counts; they become exact when TestDocumentedForms assembles
the rows, and every instruction word is checked against GNU as (arm64,
amd64, loong64, ppc64le) before landing.

## 0. Shared decisions

1. **Native masks are vectors.** A native compare yields 128 bits whose
   lanes are all ones or zero (what CMEQ, PCMPEQ, VSEQ and VCMPEQU* produce).
   The engine gets mask records of that form, so `OpVMaskVector` costs
   nothing (a copy, as `OpVReinterpret`) and mask `OpSelect` is one bit
   select. Masks crossing blocks stay lanes for now (TODO).
2. **amd64 baseline stays SSE2 (x86-64-v1).** Where SSE4.1 has a single
   instruction (PMINSD, PMAXUD, PMINUW, PACKUSDW, PCMPEQQ...), the row is
   CPU-prefixed (`CPU=sse4.1`) and the SSE2 row is a short sequence or stays
   scalarized. `VectorsRequire` and CPU profiles already name `sse4.1`.
3. **FMin/FMax fixup.** Where the target's min/max is not IEEE 754-2019
   (amd64 MINPS/MAXPS; loong64 and ppc64 are verified during
   implementation), one scheme: `r = min(a, b)`, then lanes where `a == b`
   take `a | b` (max: `a & b`), then unordered lanes take `a + b` (a quiet
   NaN). arm64 FMIN/FMAX already match.
4. **Temporaries.** arm64 V31 (the engine's FP scratch); amd64 XMM0; loong64
   vr0-vr2; ppc64 v0-v1. None is allocatable, so no row needs the engine's
   V30 rule.
5. **ppc64 lane order.** VMX packs and compares number elements big-endian;
   two-source packs swap B and C so that A's low lanes come from B.

## 1. Float lanes (Bits 32 or 64)

| Op | arm64 | amd64 (SSE2, two-address) | loong64 | ppc64le (VSX) |
| --- | --- | --- | --- | --- |
| FAdd FSub FMul FDiv | FADD/FSUB/FMUL/FDIV .4S/.2D, 4 | ADDPS/PD..DIVPS/PD, 3-4 (+MOVAPS 3 when A != B; A == C non-commutative through XMM0) | vfadd/vfsub/vfmul/vfdiv.s/.d, 4 | xvaddsp/dp, xvsubsp/dp, xvmulsp/dp, xvdivsp/dp, 4 |
| FSqrt | FSQRT, 4 | SQRTPS/PD, 3-4 | vfsqrt.s/.d, 4 | xvsqrtsp/dp, 4 |
| FMin FMax | FMIN/FMAX, 4 | MINPS/MAXPS both orders + fixup (decision 3), about 30-35 | vfmin/vfmax + fixup, about 24 | xvminsp/dp, xvmaxsp/dp + fixup, about 24 |
| FFromSigned/Unsigned (same width) | SCVTF/UCVTF, 4 | CVTDQ2PS (signed 32), 3; unsigned 32 split into halves, about 30; 64-bit lanes scalarized | vffint.s.w/.d.l, vffint.s.wu/.d.lu, 4 | xvcvsxwsp, xvcvuxwsp, xvcvsxddp, xvcvuxddp, 4 |
| FToSigned/Unsigned (saturating) | FCVTZS/FCVTZU (saturate, NaN to 0), 4 | CVTTPS2DQ + overflow/NaN fixup, about 25; unsigned and 64-bit scalarized | vftintrz.w.s/.l.d (+ .wu/.lu), 4 | xvcvspsxws/xvcvdpsxds (+ux) + NaN fixup, about 12 |

`ConversionNative` keeps the plain instruction; `ConversionSaturate` takes
the fixup only where the instruction does not already saturate.

## 2. Compares to masks

| Op | arm64 | amd64 | loong64 | ppc64le |
| --- | --- | --- | --- | --- |
| VFCompare, 14 conditions | FCMEQ/FCMGT/FCMGE with swaps; negations add MVN; Ordered/Unordered from FCMEQ a,a and b,b; 4-12 | CMPPS/CMPPD predicates EQ, LT, LE, UNORD, NEQ, NLT, NLE, ORD with swaps; OrderedNotEqual and UnorderedEqual take two, 4-14 | vfcmp.cond.s/.d covers all 14 (with swaps), 4 | xvcmpeq/gt/ge sp/dp with swaps; xxlnor/xxland/xxlor for negations and (un)ordered, 4-12 |
| VCompare, 10 conditions, 8-64 | CMEQ/CMGT/CMGE/CMHI/CMHS with swaps, NE adds MVN, 4-8 | PCMPEQ/PCMPGT B/W/D; unsigned flips sign bits through XMM0 (PCMPEQD+PSLL builds the bias), 4-20; 64-bit lanes: EQ is PCMPEQD+PSHUFD+PAND, others a sequence (SSE4.2 PCMPGTQ under `CPU=sse4.2`) | vseq/vslt/vsle (.bu/.hu/.wu/.du), NE adds vnor, 4-8 | already approved (ppc64 batch) |
| VMaskBits, any lane width | weights per width as for 16x8 (USHR, AND with a weight vector, ADDV), about 20-40 | PMOVMSKB (8), MOVMSKPS (32), MOVMSKPD (64); 16 packs first (PACKSSWB), 4-8 | vmskltz.b/.h/.w/.d + vpickve2gr, 8 | vbpermq with a bit-select index constant (POWER8), about 12; vextractbm/hm/wm/dm under `CPU=power10`, 4 |
| VMaskVector | no instruction | no instruction | no instruction | no instruction |
| Select (mask) | BSL (A holds the mask) or BIT/BIF, 4-8 | PAND/PANDN/POR through XMM0, about 12 | vbitsel.v, 4 | xxsel, 4 |

## 3. Narrowing and min/max

| Op | arm64 | amd64 | loong64 | ppc64le |
| --- | --- | --- | --- | --- |
| VNarrowSigned 16->8, 32->16, 64->32 | SQXTN + SQXTN2, 8 | PACKSSWB, PACKSSDW, 4-7; 64->32 scalarized | vssrani.b.h/.h.w/.w.d #0, two sources, 8 | vpkshss, vpkswss, vpksdss (B/C swapped), 4 |
| VNarrowUnsigned (signed in) | SQXTUN + SQXTUN2, 8 | PACKUSWB, 4; 32->16 PACKUSDW under `CPU=sse4.1`; else scalarized | vssrani.bu.h/.hu.w/.wu.d #0, 8 | vpkshus, vpkswus, vpksdus, 4 |
| MinSigned/Unsigned, MaxSigned/Unsigned | SMIN/SMAX/UMIN/UMAX 8-32, 4; 64-bit CMGT/CMHI + BSL, 8 | PMINSW, PMAXSW, PMINUB, PMAXUB, 4; PMINSB/SD, PMINUW/UD, PMAXSB/SD, PMAXUW/UD under `CPU=sse4.1`, 5; else PCMPGT + select, about 16-24 | vmin/vmax .b-.d and .bu-.du, 4 | vminsb..vminsd, vminub..vminud, vmax*, 4 |

## 4. Shifts of 8-, 16- and 64-bit lanes (arm64, amd64)

| Op | arm64 | amd64 |
| --- | --- | --- |
| ShiftLeft, ShiftRight | SHL/USHR .16B/.8H/.2D, 4 | PSLLW/PSRLW, PSLLQ/PSRLQ, 5; bytes: the word shift + PAND with a mask built in XMM0, about 14 |
| ShiftRightArithmetic | SSHR all widths (32 too), 4 | PSRAW, PSRAD, 5; bytes: unpack to words, PSRAW, PACKSSWB, about 20; 64-bit: PSRAD on the high dwords + PSRLQ + blend, about 20 |
| RotateLeft/Right | SHL + SRI (as 32-bit), 8 | two shifts and POR through XMM0, about 13; bytes about 28 |

## What approval covers

The rows above, per target, with the shared decisions in section 0
(mask records in the engine, SSE4.1-prefixed amd64 rows, the FMin/FMax
fixup, the temporaries and the ppc64 operand order). Implementation order:
section 2's masks and select first (they unlock both float compares and
min/max sequences), then float lanes, narrowing, min/max and shifts; per
target arm64, amd64, loong64, ppc64le. Each lands with its FORMS rows,
GNU as word checks, irconform under QEMU and a listing differential.
