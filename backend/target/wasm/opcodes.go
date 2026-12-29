package wasm

// The instructions, named after the specification's text format, with the
// values of its binary format tables (opcode_test.go checks them). A prefixed
// instruction keeps its prefix (0xFC or 0xFD) in the high byte and the
// subopcode's value in the low 24 bits.
const (
	// WebAssembly 2.0's one-byte instructions, with the tail-call
	// extension's ReturnCall and ReturnCallIndirect.
	Unreachable        Opcode = 0x00 // unreachable
	Nop                Opcode = 0x01 // nop
	Block              Opcode = 0x02 // block
	Loop               Opcode = 0x03 // loop
	If                 Opcode = 0x04 // if
	Else               Opcode = 0x05 // else
	End                Opcode = 0x0b // end
	Br                 Opcode = 0x0c // br
	BrIf               Opcode = 0x0d // br_if
	BrTable            Opcode = 0x0e // br_table
	Return             Opcode = 0x0f // return
	Call               Opcode = 0x10 // call
	CallIndirect       Opcode = 0x11 // call_indirect
	ReturnCall         Opcode = 0x12 // return_call
	ReturnCallIndirect Opcode = 0x13 // return_call_indirect
	Drop               Opcode = 0x1a // drop
	Select             Opcode = 0x1b // select
	SelectTyped        Opcode = 0x1c // select t
	LocalGet           Opcode = 0x20 // local.get
	LocalSet           Opcode = 0x21 // local.set
	LocalTee           Opcode = 0x22 // local.tee
	GlobalGet          Opcode = 0x23 // global.get
	GlobalSet          Opcode = 0x24 // global.set
	TableGet           Opcode = 0x25 // table.get
	TableSet           Opcode = 0x26 // table.set
	I32Load            Opcode = 0x28 // i32.load
	I64Load            Opcode = 0x29 // i64.load
	F32Load            Opcode = 0x2a // f32.load
	F64Load            Opcode = 0x2b // f64.load
	I32Load8S          Opcode = 0x2c // i32.load8_s
	I32Load8U          Opcode = 0x2d // i32.load8_u
	I32Load16S         Opcode = 0x2e // i32.load16_s
	I32Load16U         Opcode = 0x2f // i32.load16_u
	I64Load8S          Opcode = 0x30 // i64.load8_s
	I64Load8U          Opcode = 0x31 // i64.load8_u
	I64Load16S         Opcode = 0x32 // i64.load16_s
	I64Load16U         Opcode = 0x33 // i64.load16_u
	I64Load32S         Opcode = 0x34 // i64.load32_s
	I64Load32U         Opcode = 0x35 // i64.load32_u
	I32Store           Opcode = 0x36 // i32.store
	I64Store           Opcode = 0x37 // i64.store
	F32Store           Opcode = 0x38 // f32.store
	F64Store           Opcode = 0x39 // f64.store
	I32Store8          Opcode = 0x3a // i32.store8
	I32Store16         Opcode = 0x3b // i32.store16
	I64Store8          Opcode = 0x3c // i64.store8
	I64Store16         Opcode = 0x3d // i64.store16
	I64Store32         Opcode = 0x3e // i64.store32
	MemorySize         Opcode = 0x3f // memory.size
	MemoryGrow         Opcode = 0x40 // memory.grow
	I32Const           Opcode = 0x41 // i32.const
	I64Const           Opcode = 0x42 // i64.const
	F32Const           Opcode = 0x43 // f32.const
	F64Const           Opcode = 0x44 // f64.const
	I32Eqz             Opcode = 0x45 // i32.eqz
	I32Eq              Opcode = 0x46 // i32.eq
	I32Ne              Opcode = 0x47 // i32.ne
	I32LtS             Opcode = 0x48 // i32.lt_s
	I32LtU             Opcode = 0x49 // i32.lt_u
	I32GtS             Opcode = 0x4a // i32.gt_s
	I32GtU             Opcode = 0x4b // i32.gt_u
	I32LeS             Opcode = 0x4c // i32.le_s
	I32LeU             Opcode = 0x4d // i32.le_u
	I32GeS             Opcode = 0x4e // i32.ge_s
	I32GeU             Opcode = 0x4f // i32.ge_u
	I64Eqz             Opcode = 0x50 // i64.eqz
	I64Eq              Opcode = 0x51 // i64.eq
	I64Ne              Opcode = 0x52 // i64.ne
	I64LtS             Opcode = 0x53 // i64.lt_s
	I64LtU             Opcode = 0x54 // i64.lt_u
	I64GtS             Opcode = 0x55 // i64.gt_s
	I64GtU             Opcode = 0x56 // i64.gt_u
	I64LeS             Opcode = 0x57 // i64.le_s
	I64LeU             Opcode = 0x58 // i64.le_u
	I64GeS             Opcode = 0x59 // i64.ge_s
	I64GeU             Opcode = 0x5a // i64.ge_u
	F32Eq              Opcode = 0x5b // f32.eq
	F32Ne              Opcode = 0x5c // f32.ne
	F32Lt              Opcode = 0x5d // f32.lt
	F32Gt              Opcode = 0x5e // f32.gt
	F32Le              Opcode = 0x5f // f32.le
	F32Ge              Opcode = 0x60 // f32.ge
	F64Eq              Opcode = 0x61 // f64.eq
	F64Ne              Opcode = 0x62 // f64.ne
	F64Lt              Opcode = 0x63 // f64.lt
	F64Gt              Opcode = 0x64 // f64.gt
	F64Le              Opcode = 0x65 // f64.le
	F64Ge              Opcode = 0x66 // f64.ge
	I32Clz             Opcode = 0x67 // i32.clz
	I32Ctz             Opcode = 0x68 // i32.ctz
	I32Popcnt          Opcode = 0x69 // i32.popcnt
	I32Add             Opcode = 0x6a // i32.add
	I32Sub             Opcode = 0x6b // i32.sub
	I32Mul             Opcode = 0x6c // i32.mul
	I32DivS            Opcode = 0x6d // i32.div_s
	I32DivU            Opcode = 0x6e // i32.div_u
	I32RemS            Opcode = 0x6f // i32.rem_s
	I32RemU            Opcode = 0x70 // i32.rem_u
	I32And             Opcode = 0x71 // i32.and
	I32Or              Opcode = 0x72 // i32.or
	I32Xor             Opcode = 0x73 // i32.xor
	I32Shl             Opcode = 0x74 // i32.shl
	I32ShrS            Opcode = 0x75 // i32.shr_s
	I32ShrU            Opcode = 0x76 // i32.shr_u
	I32Rotl            Opcode = 0x77 // i32.rotl
	I32Rotr            Opcode = 0x78 // i32.rotr
	I64Clz             Opcode = 0x79 // i64.clz
	I64Ctz             Opcode = 0x7a // i64.ctz
	I64Popcnt          Opcode = 0x7b // i64.popcnt
	I64Add             Opcode = 0x7c // i64.add
	I64Sub             Opcode = 0x7d // i64.sub
	I64Mul             Opcode = 0x7e // i64.mul
	I64DivS            Opcode = 0x7f // i64.div_s
	I64DivU            Opcode = 0x80 // i64.div_u
	I64RemS            Opcode = 0x81 // i64.rem_s
	I64RemU            Opcode = 0x82 // i64.rem_u
	I64And             Opcode = 0x83 // i64.and
	I64Or              Opcode = 0x84 // i64.or
	I64Xor             Opcode = 0x85 // i64.xor
	I64Shl             Opcode = 0x86 // i64.shl
	I64ShrS            Opcode = 0x87 // i64.shr_s
	I64ShrU            Opcode = 0x88 // i64.shr_u
	I64Rotl            Opcode = 0x89 // i64.rotl
	I64Rotr            Opcode = 0x8a // i64.rotr
	F32Abs             Opcode = 0x8b // f32.abs
	F32Neg             Opcode = 0x8c // f32.neg
	F32Ceil            Opcode = 0x8d // f32.ceil
	F32Floor           Opcode = 0x8e // f32.floor
	F32Trunc           Opcode = 0x8f // f32.trunc
	F32Nearest         Opcode = 0x90 // f32.nearest
	F32Sqrt            Opcode = 0x91 // f32.sqrt
	F32Add             Opcode = 0x92 // f32.add
	F32Sub             Opcode = 0x93 // f32.sub
	F32Mul             Opcode = 0x94 // f32.mul
	F32Div             Opcode = 0x95 // f32.div
	F32Min             Opcode = 0x96 // f32.min
	F32Max             Opcode = 0x97 // f32.max
	F32Copysign        Opcode = 0x98 // f32.copysign
	F64Abs             Opcode = 0x99 // f64.abs
	F64Neg             Opcode = 0x9a // f64.neg
	F64Ceil            Opcode = 0x9b // f64.ceil
	F64Floor           Opcode = 0x9c // f64.floor
	F64Trunc           Opcode = 0x9d // f64.trunc
	F64Nearest         Opcode = 0x9e // f64.nearest
	F64Sqrt            Opcode = 0x9f // f64.sqrt
	F64Add             Opcode = 0xa0 // f64.add
	F64Sub             Opcode = 0xa1 // f64.sub
	F64Mul             Opcode = 0xa2 // f64.mul
	F64Div             Opcode = 0xa3 // f64.div
	F64Min             Opcode = 0xa4 // f64.min
	F64Max             Opcode = 0xa5 // f64.max
	F64Copysign        Opcode = 0xa6 // f64.copysign
	I32WrapI64         Opcode = 0xa7 // i32.wrap_i64
	I32TruncF32S       Opcode = 0xa8 // i32.trunc_f32_s
	I32TruncF32U       Opcode = 0xa9 // i32.trunc_f32_u
	I32TruncF64S       Opcode = 0xaa // i32.trunc_f64_s
	I32TruncF64U       Opcode = 0xab // i32.trunc_f64_u
	I64ExtendI32S      Opcode = 0xac // i64.extend_i32_s
	I64ExtendI32U      Opcode = 0xad // i64.extend_i32_u
	I64TruncF32S       Opcode = 0xae // i64.trunc_f32_s
	I64TruncF32U       Opcode = 0xaf // i64.trunc_f32_u
	I64TruncF64S       Opcode = 0xb0 // i64.trunc_f64_s
	I64TruncF64U       Opcode = 0xb1 // i64.trunc_f64_u
	F32ConvertI32S     Opcode = 0xb2 // f32.convert_i32_s
	F32ConvertI32U     Opcode = 0xb3 // f32.convert_i32_u
	F32ConvertI64S     Opcode = 0xb4 // f32.convert_i64_s
	F32ConvertI64U     Opcode = 0xb5 // f32.convert_i64_u
	F32DemoteF64       Opcode = 0xb6 // f32.demote_f64
	F64ConvertI32S     Opcode = 0xb7 // f64.convert_i32_s
	F64ConvertI32U     Opcode = 0xb8 // f64.convert_i32_u
	F64ConvertI64S     Opcode = 0xb9 // f64.convert_i64_s
	F64ConvertI64U     Opcode = 0xba // f64.convert_i64_u
	F64PromoteF32      Opcode = 0xbb // f64.promote_f32
	I32ReinterpretF32  Opcode = 0xbc // i32.reinterpret_f32
	I64ReinterpretF64  Opcode = 0xbd // i64.reinterpret_f64
	F32ReinterpretI32  Opcode = 0xbe // f32.reinterpret_i32
	F64ReinterpretI64  Opcode = 0xbf // f64.reinterpret_i64
	I32Extend8S        Opcode = 0xc0 // i32.extend8_s
	I32Extend16S       Opcode = 0xc1 // i32.extend16_s
	I64Extend8S        Opcode = 0xc2 // i64.extend8_s
	I64Extend16S       Opcode = 0xc3 // i64.extend16_s
	I64Extend32S       Opcode = 0xc4 // i64.extend32_s
	RefNull            Opcode = 0xd0 // ref.null
	RefIsNull          Opcode = 0xd1 // ref.is_null
	RefFunc            Opcode = 0xd2 // ref.func

	// The 0xFC prefix: saturating truncations, bulk memory and tables.
	I32TruncSatF32S Opcode = 0xfc_000000 // i32.trunc_sat_f32_s
	I32TruncSatF32U Opcode = 0xfc_000001 // i32.trunc_sat_f32_u
	I32TruncSatF64S Opcode = 0xfc_000002 // i32.trunc_sat_f64_s
	I32TruncSatF64U Opcode = 0xfc_000003 // i32.trunc_sat_f64_u
	I64TruncSatF32S Opcode = 0xfc_000004 // i64.trunc_sat_f32_s
	I64TruncSatF32U Opcode = 0xfc_000005 // i64.trunc_sat_f32_u
	I64TruncSatF64S Opcode = 0xfc_000006 // i64.trunc_sat_f64_s
	I64TruncSatF64U Opcode = 0xfc_000007 // i64.trunc_sat_f64_u
	MemoryInit      Opcode = 0xfc_000008 // memory.init
	DataDrop        Opcode = 0xfc_000009 // data.drop
	MemoryCopy      Opcode = 0xfc_00000a // memory.copy
	MemoryFill      Opcode = 0xfc_00000b // memory.fill
	TableInit       Opcode = 0xfc_00000c // table.init
	ElemDrop        Opcode = 0xfc_00000d // elem.drop
	TableCopy       Opcode = 0xfc_00000e // table.copy
	TableGrow       Opcode = 0xfc_00000f // table.grow
	TableSize       Opcode = 0xfc_000010 // table.size
	TableFill       Opcode = 0xfc_000011 // table.fill

	// The 0xFD prefix: SIMD128, then the relaxed-simd extension from 0x100.
	V128Load                      Opcode = 0xfd_000000 // v128.load
	V128Load8x8S                  Opcode = 0xfd_000001 // v128.load8x8_s
	V128Load8x8U                  Opcode = 0xfd_000002 // v128.load8x8_u
	V128Load16x4S                 Opcode = 0xfd_000003 // v128.load16x4_s
	V128Load16x4U                 Opcode = 0xfd_000004 // v128.load16x4_u
	V128Load32x2S                 Opcode = 0xfd_000005 // v128.load32x2_s
	V128Load32x2U                 Opcode = 0xfd_000006 // v128.load32x2_u
	V128Load8Splat                Opcode = 0xfd_000007 // v128.load8_splat
	V128Load16Splat               Opcode = 0xfd_000008 // v128.load16_splat
	V128Load32Splat               Opcode = 0xfd_000009 // v128.load32_splat
	V128Load64Splat               Opcode = 0xfd_00000a // v128.load64_splat
	V128Store                     Opcode = 0xfd_00000b // v128.store
	V128Const                     Opcode = 0xfd_00000c // v128.const
	I8x16Shuffle                  Opcode = 0xfd_00000d // i8x16.shuffle
	I8x16Swizzle                  Opcode = 0xfd_00000e // i8x16.swizzle
	I8x16Splat                    Opcode = 0xfd_00000f // i8x16.splat
	I16x8Splat                    Opcode = 0xfd_000010 // i16x8.splat
	I32x4Splat                    Opcode = 0xfd_000011 // i32x4.splat
	I64x2Splat                    Opcode = 0xfd_000012 // i64x2.splat
	F32x4Splat                    Opcode = 0xfd_000013 // f32x4.splat
	F64x2Splat                    Opcode = 0xfd_000014 // f64x2.splat
	I8x16ExtractLaneS             Opcode = 0xfd_000015 // i8x16.extract_lane_s
	I8x16ExtractLaneU             Opcode = 0xfd_000016 // i8x16.extract_lane_u
	I8x16ReplaceLane              Opcode = 0xfd_000017 // i8x16.replace_lane
	I16x8ExtractLaneS             Opcode = 0xfd_000018 // i16x8.extract_lane_s
	I16x8ExtractLaneU             Opcode = 0xfd_000019 // i16x8.extract_lane_u
	I16x8ReplaceLane              Opcode = 0xfd_00001a // i16x8.replace_lane
	I32x4ExtractLane              Opcode = 0xfd_00001b // i32x4.extract_lane
	I32x4ReplaceLane              Opcode = 0xfd_00001c // i32x4.replace_lane
	I64x2ExtractLane              Opcode = 0xfd_00001d // i64x2.extract_lane
	I64x2ReplaceLane              Opcode = 0xfd_00001e // i64x2.replace_lane
	F32x4ExtractLane              Opcode = 0xfd_00001f // f32x4.extract_lane
	F32x4ReplaceLane              Opcode = 0xfd_000020 // f32x4.replace_lane
	F64x2ExtractLane              Opcode = 0xfd_000021 // f64x2.extract_lane
	F64x2ReplaceLane              Opcode = 0xfd_000022 // f64x2.replace_lane
	I8x16Eq                       Opcode = 0xfd_000023 // i8x16.eq
	I8x16Ne                       Opcode = 0xfd_000024 // i8x16.ne
	I8x16LtS                      Opcode = 0xfd_000025 // i8x16.lt_s
	I8x16LtU                      Opcode = 0xfd_000026 // i8x16.lt_u
	I8x16GtS                      Opcode = 0xfd_000027 // i8x16.gt_s
	I8x16GtU                      Opcode = 0xfd_000028 // i8x16.gt_u
	I8x16LeS                      Opcode = 0xfd_000029 // i8x16.le_s
	I8x16LeU                      Opcode = 0xfd_00002a // i8x16.le_u
	I8x16GeS                      Opcode = 0xfd_00002b // i8x16.ge_s
	I8x16GeU                      Opcode = 0xfd_00002c // i8x16.ge_u
	I16x8Eq                       Opcode = 0xfd_00002d // i16x8.eq
	I16x8Ne                       Opcode = 0xfd_00002e // i16x8.ne
	I16x8LtS                      Opcode = 0xfd_00002f // i16x8.lt_s
	I16x8LtU                      Opcode = 0xfd_000030 // i16x8.lt_u
	I16x8GtS                      Opcode = 0xfd_000031 // i16x8.gt_s
	I16x8GtU                      Opcode = 0xfd_000032 // i16x8.gt_u
	I16x8LeS                      Opcode = 0xfd_000033 // i16x8.le_s
	I16x8LeU                      Opcode = 0xfd_000034 // i16x8.le_u
	I16x8GeS                      Opcode = 0xfd_000035 // i16x8.ge_s
	I16x8GeU                      Opcode = 0xfd_000036 // i16x8.ge_u
	I32x4Eq                       Opcode = 0xfd_000037 // i32x4.eq
	I32x4Ne                       Opcode = 0xfd_000038 // i32x4.ne
	I32x4LtS                      Opcode = 0xfd_000039 // i32x4.lt_s
	I32x4LtU                      Opcode = 0xfd_00003a // i32x4.lt_u
	I32x4GtS                      Opcode = 0xfd_00003b // i32x4.gt_s
	I32x4GtU                      Opcode = 0xfd_00003c // i32x4.gt_u
	I32x4LeS                      Opcode = 0xfd_00003d // i32x4.le_s
	I32x4LeU                      Opcode = 0xfd_00003e // i32x4.le_u
	I32x4GeS                      Opcode = 0xfd_00003f // i32x4.ge_s
	I32x4GeU                      Opcode = 0xfd_000040 // i32x4.ge_u
	F32x4Eq                       Opcode = 0xfd_000041 // f32x4.eq
	F32x4Ne                       Opcode = 0xfd_000042 // f32x4.ne
	F32x4Lt                       Opcode = 0xfd_000043 // f32x4.lt
	F32x4Gt                       Opcode = 0xfd_000044 // f32x4.gt
	F32x4Le                       Opcode = 0xfd_000045 // f32x4.le
	F32x4Ge                       Opcode = 0xfd_000046 // f32x4.ge
	F64x2Eq                       Opcode = 0xfd_000047 // f64x2.eq
	F64x2Ne                       Opcode = 0xfd_000048 // f64x2.ne
	F64x2Lt                       Opcode = 0xfd_000049 // f64x2.lt
	F64x2Gt                       Opcode = 0xfd_00004a // f64x2.gt
	F64x2Le                       Opcode = 0xfd_00004b // f64x2.le
	F64x2Ge                       Opcode = 0xfd_00004c // f64x2.ge
	V128Not                       Opcode = 0xfd_00004d // v128.not
	V128And                       Opcode = 0xfd_00004e // v128.and
	V128Andnot                    Opcode = 0xfd_00004f // v128.andnot
	V128Or                        Opcode = 0xfd_000050 // v128.or
	V128Xor                       Opcode = 0xfd_000051 // v128.xor
	V128Bitselect                 Opcode = 0xfd_000052 // v128.bitselect
	V128AnyTrue                   Opcode = 0xfd_000053 // v128.any_true
	V128Load8Lane                 Opcode = 0xfd_000054 // v128.load8_lane
	V128Load16Lane                Opcode = 0xfd_000055 // v128.load16_lane
	V128Load32Lane                Opcode = 0xfd_000056 // v128.load32_lane
	V128Load64Lane                Opcode = 0xfd_000057 // v128.load64_lane
	V128Store8Lane                Opcode = 0xfd_000058 // v128.store8_lane
	V128Store16Lane               Opcode = 0xfd_000059 // v128.store16_lane
	V128Store32Lane               Opcode = 0xfd_00005a // v128.store32_lane
	V128Store64Lane               Opcode = 0xfd_00005b // v128.store64_lane
	V128Load32Zero                Opcode = 0xfd_00005c // v128.load32_zero
	V128Load64Zero                Opcode = 0xfd_00005d // v128.load64_zero
	F32x4DemoteF64x2Zero          Opcode = 0xfd_00005e // f32x4.demote_f64x2_zero
	F64x2PromoteLowF32x4          Opcode = 0xfd_00005f // f64x2.promote_low_f32x4
	I8x16Abs                      Opcode = 0xfd_000060 // i8x16.abs
	I8x16Neg                      Opcode = 0xfd_000061 // i8x16.neg
	I8x16Popcnt                   Opcode = 0xfd_000062 // i8x16.popcnt
	I8x16AllTrue                  Opcode = 0xfd_000063 // i8x16.all_true
	I8x16Bitmask                  Opcode = 0xfd_000064 // i8x16.bitmask
	I8x16NarrowI16x8S             Opcode = 0xfd_000065 // i8x16.narrow_i16x8_s
	I8x16NarrowI16x8U             Opcode = 0xfd_000066 // i8x16.narrow_i16x8_u
	F32x4Ceil                     Opcode = 0xfd_000067 // f32x4.ceil
	F32x4Floor                    Opcode = 0xfd_000068 // f32x4.floor
	F32x4Trunc                    Opcode = 0xfd_000069 // f32x4.trunc
	F32x4Nearest                  Opcode = 0xfd_00006a // f32x4.nearest
	I8x16Shl                      Opcode = 0xfd_00006b // i8x16.shl
	I8x16ShrS                     Opcode = 0xfd_00006c // i8x16.shr_s
	I8x16ShrU                     Opcode = 0xfd_00006d // i8x16.shr_u
	I8x16Add                      Opcode = 0xfd_00006e // i8x16.add
	I8x16AddSatS                  Opcode = 0xfd_00006f // i8x16.add_sat_s
	I8x16AddSatU                  Opcode = 0xfd_000070 // i8x16.add_sat_u
	I8x16Sub                      Opcode = 0xfd_000071 // i8x16.sub
	I8x16SubSatS                  Opcode = 0xfd_000072 // i8x16.sub_sat_s
	I8x16SubSatU                  Opcode = 0xfd_000073 // i8x16.sub_sat_u
	F64x2Ceil                     Opcode = 0xfd_000074 // f64x2.ceil
	F64x2Floor                    Opcode = 0xfd_000075 // f64x2.floor
	I8x16MinS                     Opcode = 0xfd_000076 // i8x16.min_s
	I8x16MinU                     Opcode = 0xfd_000077 // i8x16.min_u
	I8x16MaxS                     Opcode = 0xfd_000078 // i8x16.max_s
	I8x16MaxU                     Opcode = 0xfd_000079 // i8x16.max_u
	F64x2Trunc                    Opcode = 0xfd_00007a // f64x2.trunc
	I8x16AvgrU                    Opcode = 0xfd_00007b // i8x16.avgr_u
	I16x8ExtaddPairwiseI8x16S     Opcode = 0xfd_00007c // i16x8.extadd_pairwise_i8x16_s
	I16x8ExtaddPairwiseI8x16U     Opcode = 0xfd_00007d // i16x8.extadd_pairwise_i8x16_u
	I32x4ExtaddPairwiseI16x8S     Opcode = 0xfd_00007e // i32x4.extadd_pairwise_i16x8_s
	I32x4ExtaddPairwiseI16x8U     Opcode = 0xfd_00007f // i32x4.extadd_pairwise_i16x8_u
	I16x8Abs                      Opcode = 0xfd_000080 // i16x8.abs
	I16x8Neg                      Opcode = 0xfd_000081 // i16x8.neg
	I16x8Q15mulrSatS              Opcode = 0xfd_000082 // i16x8.q15mulr_sat_s
	I16x8AllTrue                  Opcode = 0xfd_000083 // i16x8.all_true
	I16x8Bitmask                  Opcode = 0xfd_000084 // i16x8.bitmask
	I16x8NarrowI32x4S             Opcode = 0xfd_000085 // i16x8.narrow_i32x4_s
	I16x8NarrowI32x4U             Opcode = 0xfd_000086 // i16x8.narrow_i32x4_u
	I16x8ExtendLowI8x16S          Opcode = 0xfd_000087 // i16x8.extend_low_i8x16_s
	I16x8ExtendHighI8x16S         Opcode = 0xfd_000088 // i16x8.extend_high_i8x16_s
	I16x8ExtendLowI8x16U          Opcode = 0xfd_000089 // i16x8.extend_low_i8x16_u
	I16x8ExtendHighI8x16U         Opcode = 0xfd_00008a // i16x8.extend_high_i8x16_u
	I16x8Shl                      Opcode = 0xfd_00008b // i16x8.shl
	I16x8ShrS                     Opcode = 0xfd_00008c // i16x8.shr_s
	I16x8ShrU                     Opcode = 0xfd_00008d // i16x8.shr_u
	I16x8Add                      Opcode = 0xfd_00008e // i16x8.add
	I16x8AddSatS                  Opcode = 0xfd_00008f // i16x8.add_sat_s
	I16x8AddSatU                  Opcode = 0xfd_000090 // i16x8.add_sat_u
	I16x8Sub                      Opcode = 0xfd_000091 // i16x8.sub
	I16x8SubSatS                  Opcode = 0xfd_000092 // i16x8.sub_sat_s
	I16x8SubSatU                  Opcode = 0xfd_000093 // i16x8.sub_sat_u
	F64x2Nearest                  Opcode = 0xfd_000094 // f64x2.nearest
	I16x8Mul                      Opcode = 0xfd_000095 // i16x8.mul
	I16x8MinS                     Opcode = 0xfd_000096 // i16x8.min_s
	I16x8MinU                     Opcode = 0xfd_000097 // i16x8.min_u
	I16x8MaxS                     Opcode = 0xfd_000098 // i16x8.max_s
	I16x8MaxU                     Opcode = 0xfd_000099 // i16x8.max_u
	I16x8AvgrU                    Opcode = 0xfd_00009b // i16x8.avgr_u
	I16x8ExtmulLowI8x16S          Opcode = 0xfd_00009c // i16x8.extmul_low_i8x16_s
	I16x8ExtmulHighI8x16S         Opcode = 0xfd_00009d // i16x8.extmul_high_i8x16_s
	I16x8ExtmulLowI8x16U          Opcode = 0xfd_00009e // i16x8.extmul_low_i8x16_u
	I16x8ExtmulHighI8x16U         Opcode = 0xfd_00009f // i16x8.extmul_high_i8x16_u
	I32x4Abs                      Opcode = 0xfd_0000a0 // i32x4.abs
	I32x4Neg                      Opcode = 0xfd_0000a1 // i32x4.neg
	I32x4AllTrue                  Opcode = 0xfd_0000a3 // i32x4.all_true
	I32x4Bitmask                  Opcode = 0xfd_0000a4 // i32x4.bitmask
	I32x4ExtendLowI16x8S          Opcode = 0xfd_0000a7 // i32x4.extend_low_i16x8_s
	I32x4ExtendHighI16x8S         Opcode = 0xfd_0000a8 // i32x4.extend_high_i16x8_s
	I32x4ExtendLowI16x8U          Opcode = 0xfd_0000a9 // i32x4.extend_low_i16x8_u
	I32x4ExtendHighI16x8U         Opcode = 0xfd_0000aa // i32x4.extend_high_i16x8_u
	I32x4Shl                      Opcode = 0xfd_0000ab // i32x4.shl
	I32x4ShrS                     Opcode = 0xfd_0000ac // i32x4.shr_s
	I32x4ShrU                     Opcode = 0xfd_0000ad // i32x4.shr_u
	I32x4Add                      Opcode = 0xfd_0000ae // i32x4.add
	I32x4Sub                      Opcode = 0xfd_0000b1 // i32x4.sub
	I32x4Mul                      Opcode = 0xfd_0000b5 // i32x4.mul
	I32x4MinS                     Opcode = 0xfd_0000b6 // i32x4.min_s
	I32x4MinU                     Opcode = 0xfd_0000b7 // i32x4.min_u
	I32x4MaxS                     Opcode = 0xfd_0000b8 // i32x4.max_s
	I32x4MaxU                     Opcode = 0xfd_0000b9 // i32x4.max_u
	I32x4DotI16x8S                Opcode = 0xfd_0000ba // i32x4.dot_i16x8_s
	I32x4ExtmulLowI16x8S          Opcode = 0xfd_0000bc // i32x4.extmul_low_i16x8_s
	I32x4ExtmulHighI16x8S         Opcode = 0xfd_0000bd // i32x4.extmul_high_i16x8_s
	I32x4ExtmulLowI16x8U          Opcode = 0xfd_0000be // i32x4.extmul_low_i16x8_u
	I32x4ExtmulHighI16x8U         Opcode = 0xfd_0000bf // i32x4.extmul_high_i16x8_u
	I64x2Abs                      Opcode = 0xfd_0000c0 // i64x2.abs
	I64x2Neg                      Opcode = 0xfd_0000c1 // i64x2.neg
	I64x2AllTrue                  Opcode = 0xfd_0000c3 // i64x2.all_true
	I64x2Bitmask                  Opcode = 0xfd_0000c4 // i64x2.bitmask
	I64x2ExtendLowI32x4S          Opcode = 0xfd_0000c7 // i64x2.extend_low_i32x4_s
	I64x2ExtendHighI32x4S         Opcode = 0xfd_0000c8 // i64x2.extend_high_i32x4_s
	I64x2ExtendLowI32x4U          Opcode = 0xfd_0000c9 // i64x2.extend_low_i32x4_u
	I64x2ExtendHighI32x4U         Opcode = 0xfd_0000ca // i64x2.extend_high_i32x4_u
	I64x2Shl                      Opcode = 0xfd_0000cb // i64x2.shl
	I64x2ShrS                     Opcode = 0xfd_0000cc // i64x2.shr_s
	I64x2ShrU                     Opcode = 0xfd_0000cd // i64x2.shr_u
	I64x2Add                      Opcode = 0xfd_0000ce // i64x2.add
	I64x2Sub                      Opcode = 0xfd_0000d1 // i64x2.sub
	I64x2Mul                      Opcode = 0xfd_0000d5 // i64x2.mul
	I64x2Eq                       Opcode = 0xfd_0000d6 // i64x2.eq
	I64x2Ne                       Opcode = 0xfd_0000d7 // i64x2.ne
	I64x2LtS                      Opcode = 0xfd_0000d8 // i64x2.lt_s
	I64x2GtS                      Opcode = 0xfd_0000d9 // i64x2.gt_s
	I64x2LeS                      Opcode = 0xfd_0000da // i64x2.le_s
	I64x2GeS                      Opcode = 0xfd_0000db // i64x2.ge_s
	I64x2ExtmulLowI32x4S          Opcode = 0xfd_0000dc // i64x2.extmul_low_i32x4_s
	I64x2ExtmulHighI32x4S         Opcode = 0xfd_0000dd // i64x2.extmul_high_i32x4_s
	I64x2ExtmulLowI32x4U          Opcode = 0xfd_0000de // i64x2.extmul_low_i32x4_u
	I64x2ExtmulHighI32x4U         Opcode = 0xfd_0000df // i64x2.extmul_high_i32x4_u
	F32x4Abs                      Opcode = 0xfd_0000e0 // f32x4.abs
	F32x4Neg                      Opcode = 0xfd_0000e1 // f32x4.neg
	F32x4Sqrt                     Opcode = 0xfd_0000e3 // f32x4.sqrt
	F32x4Add                      Opcode = 0xfd_0000e4 // f32x4.add
	F32x4Sub                      Opcode = 0xfd_0000e5 // f32x4.sub
	F32x4Mul                      Opcode = 0xfd_0000e6 // f32x4.mul
	F32x4Div                      Opcode = 0xfd_0000e7 // f32x4.div
	F32x4Min                      Opcode = 0xfd_0000e8 // f32x4.min
	F32x4Max                      Opcode = 0xfd_0000e9 // f32x4.max
	F32x4Pmin                     Opcode = 0xfd_0000ea // f32x4.pmin
	F32x4Pmax                     Opcode = 0xfd_0000eb // f32x4.pmax
	F64x2Abs                      Opcode = 0xfd_0000ec // f64x2.abs
	F64x2Neg                      Opcode = 0xfd_0000ed // f64x2.neg
	F64x2Sqrt                     Opcode = 0xfd_0000ef // f64x2.sqrt
	F64x2Add                      Opcode = 0xfd_0000f0 // f64x2.add
	F64x2Sub                      Opcode = 0xfd_0000f1 // f64x2.sub
	F64x2Mul                      Opcode = 0xfd_0000f2 // f64x2.mul
	F64x2Div                      Opcode = 0xfd_0000f3 // f64x2.div
	F64x2Min                      Opcode = 0xfd_0000f4 // f64x2.min
	F64x2Max                      Opcode = 0xfd_0000f5 // f64x2.max
	F64x2Pmin                     Opcode = 0xfd_0000f6 // f64x2.pmin
	F64x2Pmax                     Opcode = 0xfd_0000f7 // f64x2.pmax
	I32x4TruncSatF32x4S           Opcode = 0xfd_0000f8 // i32x4.trunc_sat_f32x4_s
	I32x4TruncSatF32x4U           Opcode = 0xfd_0000f9 // i32x4.trunc_sat_f32x4_u
	F32x4ConvertI32x4S            Opcode = 0xfd_0000fa // f32x4.convert_i32x4_s
	F32x4ConvertI32x4U            Opcode = 0xfd_0000fb // f32x4.convert_i32x4_u
	I32x4TruncSatF64x2SZero       Opcode = 0xfd_0000fc // i32x4.trunc_sat_f64x2_s_zero
	I32x4TruncSatF64x2UZero       Opcode = 0xfd_0000fd // i32x4.trunc_sat_f64x2_u_zero
	F64x2ConvertLowI32x4S         Opcode = 0xfd_0000fe // f64x2.convert_low_i32x4_s
	F64x2ConvertLowI32x4U         Opcode = 0xfd_0000ff // f64x2.convert_low_i32x4_u
	I8x16RelaxedSwizzle           Opcode = 0xfd_000100 // i8x16.relaxed_swizzle
	I32x4RelaxedTruncF32x4S       Opcode = 0xfd_000101 // i32x4.relaxed_trunc_f32x4_s
	I32x4RelaxedTruncF32x4U       Opcode = 0xfd_000102 // i32x4.relaxed_trunc_f32x4_u
	I32x4RelaxedTruncF64x2SZero   Opcode = 0xfd_000103 // i32x4.relaxed_trunc_f64x2_s_zero
	I32x4RelaxedTruncF64x2UZero   Opcode = 0xfd_000104 // i32x4.relaxed_trunc_f64x2_u_zero
	F32x4RelaxedMadd              Opcode = 0xfd_000105 // f32x4.relaxed_madd
	F32x4RelaxedNmadd             Opcode = 0xfd_000106 // f32x4.relaxed_nmadd
	F64x2RelaxedMadd              Opcode = 0xfd_000107 // f64x2.relaxed_madd
	F64x2RelaxedNmadd             Opcode = 0xfd_000108 // f64x2.relaxed_nmadd
	I8x16RelaxedLaneselect        Opcode = 0xfd_000109 // i8x16.relaxed_laneselect
	I16x8RelaxedLaneselect        Opcode = 0xfd_00010a // i16x8.relaxed_laneselect
	I32x4RelaxedLaneselect        Opcode = 0xfd_00010b // i32x4.relaxed_laneselect
	I64x2RelaxedLaneselect        Opcode = 0xfd_00010c // i64x2.relaxed_laneselect
	F32x4RelaxedMin               Opcode = 0xfd_00010d // f32x4.relaxed_min
	F32x4RelaxedMax               Opcode = 0xfd_00010e // f32x4.relaxed_max
	F64x2RelaxedMin               Opcode = 0xfd_00010f // f64x2.relaxed_min
	F64x2RelaxedMax               Opcode = 0xfd_000110 // f64x2.relaxed_max
	I16x8RelaxedQ15mulrS          Opcode = 0xfd_000111 // i16x8.relaxed_q15mulr_s
	I16x8RelaxedDotI8x16I7x16S    Opcode = 0xfd_000112 // i16x8.relaxed_dot_i8x16_i7x16_s
	I32x4RelaxedDotI8x16I7x16AddS Opcode = 0xfd_000113 // i32x4.relaxed_dot_i8x16_i7x16_add_s
)

// opcodeTable lists every instruction with its text name, immediate kind,
// natural alignment (log2, for memory accesses) and lane count.
var opcodeTable = [...]opcodeInfo{
	{Unreachable, "unreachable", immNone, 0, 0},
	{Nop, "nop", immNone, 0, 0},
	{Block, "block", immBlock, 0, 0},
	{Loop, "loop", immBlock, 0, 0},
	{If, "if", immBlock, 0, 0},
	{Else, "else", immNone, 0, 0},
	{End, "end", immNone, 0, 0},
	{Br, "br", immIndex, 0, 0},
	{BrIf, "br_if", immIndex, 0, 0},
	{BrTable, "br_table", immBrTable, 0, 0},
	{Return, "return", immNone, 0, 0},
	{Call, "call", immIndex, 0, 0},
	{CallIndirect, "call_indirect", immIndices, 0, 0},
	{ReturnCall, "return_call", immIndex, 0, 0},
	{ReturnCallIndirect, "return_call_indirect", immIndices, 0, 0},
	{Drop, "drop", immNone, 0, 0},
	{Select, "select", immNone, 0, 0},
	{SelectTyped, "select", immSelect, 0, 0},
	{LocalGet, "local.get", immIndex, 0, 0},
	{LocalSet, "local.set", immIndex, 0, 0},
	{LocalTee, "local.tee", immIndex, 0, 0},
	{GlobalGet, "global.get", immIndex, 0, 0},
	{GlobalSet, "global.set", immIndex, 0, 0},
	{TableGet, "table.get", immIndex, 0, 0},
	{TableSet, "table.set", immIndex, 0, 0},
	{I32Load, "i32.load", immMemory, 2, 0},
	{I64Load, "i64.load", immMemory, 3, 0},
	{F32Load, "f32.load", immMemory, 2, 0},
	{F64Load, "f64.load", immMemory, 3, 0},
	{I32Load8S, "i32.load8_s", immMemory, 0, 0},
	{I32Load8U, "i32.load8_u", immMemory, 0, 0},
	{I32Load16S, "i32.load16_s", immMemory, 1, 0},
	{I32Load16U, "i32.load16_u", immMemory, 1, 0},
	{I64Load8S, "i64.load8_s", immMemory, 0, 0},
	{I64Load8U, "i64.load8_u", immMemory, 0, 0},
	{I64Load16S, "i64.load16_s", immMemory, 1, 0},
	{I64Load16U, "i64.load16_u", immMemory, 1, 0},
	{I64Load32S, "i64.load32_s", immMemory, 2, 0},
	{I64Load32U, "i64.load32_u", immMemory, 2, 0},
	{I32Store, "i32.store", immMemory, 2, 0},
	{I64Store, "i64.store", immMemory, 3, 0},
	{F32Store, "f32.store", immMemory, 2, 0},
	{F64Store, "f64.store", immMemory, 3, 0},
	{I32Store8, "i32.store8", immMemory, 0, 0},
	{I32Store16, "i32.store16", immMemory, 1, 0},
	{I64Store8, "i64.store8", immMemory, 0, 0},
	{I64Store16, "i64.store16", immMemory, 1, 0},
	{I64Store32, "i64.store32", immMemory, 2, 0},
	{MemorySize, "memory.size", immIndex, 0, 0},
	{MemoryGrow, "memory.grow", immIndex, 0, 0},
	{I32Const, "i32.const", immConst, 0, 0},
	{I64Const, "i64.const", immConst, 0, 0},
	{F32Const, "f32.const", immConst, 0, 0},
	{F64Const, "f64.const", immConst, 0, 0},
	{I32Eqz, "i32.eqz", immNone, 0, 0},
	{I32Eq, "i32.eq", immNone, 0, 0},
	{I32Ne, "i32.ne", immNone, 0, 0},
	{I32LtS, "i32.lt_s", immNone, 0, 0},
	{I32LtU, "i32.lt_u", immNone, 0, 0},
	{I32GtS, "i32.gt_s", immNone, 0, 0},
	{I32GtU, "i32.gt_u", immNone, 0, 0},
	{I32LeS, "i32.le_s", immNone, 0, 0},
	{I32LeU, "i32.le_u", immNone, 0, 0},
	{I32GeS, "i32.ge_s", immNone, 0, 0},
	{I32GeU, "i32.ge_u", immNone, 0, 0},
	{I64Eqz, "i64.eqz", immNone, 0, 0},
	{I64Eq, "i64.eq", immNone, 0, 0},
	{I64Ne, "i64.ne", immNone, 0, 0},
	{I64LtS, "i64.lt_s", immNone, 0, 0},
	{I64LtU, "i64.lt_u", immNone, 0, 0},
	{I64GtS, "i64.gt_s", immNone, 0, 0},
	{I64GtU, "i64.gt_u", immNone, 0, 0},
	{I64LeS, "i64.le_s", immNone, 0, 0},
	{I64LeU, "i64.le_u", immNone, 0, 0},
	{I64GeS, "i64.ge_s", immNone, 0, 0},
	{I64GeU, "i64.ge_u", immNone, 0, 0},
	{F32Eq, "f32.eq", immNone, 0, 0},
	{F32Ne, "f32.ne", immNone, 0, 0},
	{F32Lt, "f32.lt", immNone, 0, 0},
	{F32Gt, "f32.gt", immNone, 0, 0},
	{F32Le, "f32.le", immNone, 0, 0},
	{F32Ge, "f32.ge", immNone, 0, 0},
	{F64Eq, "f64.eq", immNone, 0, 0},
	{F64Ne, "f64.ne", immNone, 0, 0},
	{F64Lt, "f64.lt", immNone, 0, 0},
	{F64Gt, "f64.gt", immNone, 0, 0},
	{F64Le, "f64.le", immNone, 0, 0},
	{F64Ge, "f64.ge", immNone, 0, 0},
	{I32Clz, "i32.clz", immNone, 0, 0},
	{I32Ctz, "i32.ctz", immNone, 0, 0},
	{I32Popcnt, "i32.popcnt", immNone, 0, 0},
	{I32Add, "i32.add", immNone, 0, 0},
	{I32Sub, "i32.sub", immNone, 0, 0},
	{I32Mul, "i32.mul", immNone, 0, 0},
	{I32DivS, "i32.div_s", immNone, 0, 0},
	{I32DivU, "i32.div_u", immNone, 0, 0},
	{I32RemS, "i32.rem_s", immNone, 0, 0},
	{I32RemU, "i32.rem_u", immNone, 0, 0},
	{I32And, "i32.and", immNone, 0, 0},
	{I32Or, "i32.or", immNone, 0, 0},
	{I32Xor, "i32.xor", immNone, 0, 0},
	{I32Shl, "i32.shl", immNone, 0, 0},
	{I32ShrS, "i32.shr_s", immNone, 0, 0},
	{I32ShrU, "i32.shr_u", immNone, 0, 0},
	{I32Rotl, "i32.rotl", immNone, 0, 0},
	{I32Rotr, "i32.rotr", immNone, 0, 0},
	{I64Clz, "i64.clz", immNone, 0, 0},
	{I64Ctz, "i64.ctz", immNone, 0, 0},
	{I64Popcnt, "i64.popcnt", immNone, 0, 0},
	{I64Add, "i64.add", immNone, 0, 0},
	{I64Sub, "i64.sub", immNone, 0, 0},
	{I64Mul, "i64.mul", immNone, 0, 0},
	{I64DivS, "i64.div_s", immNone, 0, 0},
	{I64DivU, "i64.div_u", immNone, 0, 0},
	{I64RemS, "i64.rem_s", immNone, 0, 0},
	{I64RemU, "i64.rem_u", immNone, 0, 0},
	{I64And, "i64.and", immNone, 0, 0},
	{I64Or, "i64.or", immNone, 0, 0},
	{I64Xor, "i64.xor", immNone, 0, 0},
	{I64Shl, "i64.shl", immNone, 0, 0},
	{I64ShrS, "i64.shr_s", immNone, 0, 0},
	{I64ShrU, "i64.shr_u", immNone, 0, 0},
	{I64Rotl, "i64.rotl", immNone, 0, 0},
	{I64Rotr, "i64.rotr", immNone, 0, 0},
	{F32Abs, "f32.abs", immNone, 0, 0},
	{F32Neg, "f32.neg", immNone, 0, 0},
	{F32Ceil, "f32.ceil", immNone, 0, 0},
	{F32Floor, "f32.floor", immNone, 0, 0},
	{F32Trunc, "f32.trunc", immNone, 0, 0},
	{F32Nearest, "f32.nearest", immNone, 0, 0},
	{F32Sqrt, "f32.sqrt", immNone, 0, 0},
	{F32Add, "f32.add", immNone, 0, 0},
	{F32Sub, "f32.sub", immNone, 0, 0},
	{F32Mul, "f32.mul", immNone, 0, 0},
	{F32Div, "f32.div", immNone, 0, 0},
	{F32Min, "f32.min", immNone, 0, 0},
	{F32Max, "f32.max", immNone, 0, 0},
	{F32Copysign, "f32.copysign", immNone, 0, 0},
	{F64Abs, "f64.abs", immNone, 0, 0},
	{F64Neg, "f64.neg", immNone, 0, 0},
	{F64Ceil, "f64.ceil", immNone, 0, 0},
	{F64Floor, "f64.floor", immNone, 0, 0},
	{F64Trunc, "f64.trunc", immNone, 0, 0},
	{F64Nearest, "f64.nearest", immNone, 0, 0},
	{F64Sqrt, "f64.sqrt", immNone, 0, 0},
	{F64Add, "f64.add", immNone, 0, 0},
	{F64Sub, "f64.sub", immNone, 0, 0},
	{F64Mul, "f64.mul", immNone, 0, 0},
	{F64Div, "f64.div", immNone, 0, 0},
	{F64Min, "f64.min", immNone, 0, 0},
	{F64Max, "f64.max", immNone, 0, 0},
	{F64Copysign, "f64.copysign", immNone, 0, 0},
	{I32WrapI64, "i32.wrap_i64", immNone, 0, 0},
	{I32TruncF32S, "i32.trunc_f32_s", immNone, 0, 0},
	{I32TruncF32U, "i32.trunc_f32_u", immNone, 0, 0},
	{I32TruncF64S, "i32.trunc_f64_s", immNone, 0, 0},
	{I32TruncF64U, "i32.trunc_f64_u", immNone, 0, 0},
	{I64ExtendI32S, "i64.extend_i32_s", immNone, 0, 0},
	{I64ExtendI32U, "i64.extend_i32_u", immNone, 0, 0},
	{I64TruncF32S, "i64.trunc_f32_s", immNone, 0, 0},
	{I64TruncF32U, "i64.trunc_f32_u", immNone, 0, 0},
	{I64TruncF64S, "i64.trunc_f64_s", immNone, 0, 0},
	{I64TruncF64U, "i64.trunc_f64_u", immNone, 0, 0},
	{F32ConvertI32S, "f32.convert_i32_s", immNone, 0, 0},
	{F32ConvertI32U, "f32.convert_i32_u", immNone, 0, 0},
	{F32ConvertI64S, "f32.convert_i64_s", immNone, 0, 0},
	{F32ConvertI64U, "f32.convert_i64_u", immNone, 0, 0},
	{F32DemoteF64, "f32.demote_f64", immNone, 0, 0},
	{F64ConvertI32S, "f64.convert_i32_s", immNone, 0, 0},
	{F64ConvertI32U, "f64.convert_i32_u", immNone, 0, 0},
	{F64ConvertI64S, "f64.convert_i64_s", immNone, 0, 0},
	{F64ConvertI64U, "f64.convert_i64_u", immNone, 0, 0},
	{F64PromoteF32, "f64.promote_f32", immNone, 0, 0},
	{I32ReinterpretF32, "i32.reinterpret_f32", immNone, 0, 0},
	{I64ReinterpretF64, "i64.reinterpret_f64", immNone, 0, 0},
	{F32ReinterpretI32, "f32.reinterpret_i32", immNone, 0, 0},
	{F64ReinterpretI64, "f64.reinterpret_i64", immNone, 0, 0},
	{I32Extend8S, "i32.extend8_s", immNone, 0, 0},
	{I32Extend16S, "i32.extend16_s", immNone, 0, 0},
	{I64Extend8S, "i64.extend8_s", immNone, 0, 0},
	{I64Extend16S, "i64.extend16_s", immNone, 0, 0},
	{I64Extend32S, "i64.extend32_s", immNone, 0, 0},
	{RefNull, "ref.null", immRefNull, 0, 0},
	{RefIsNull, "ref.is_null", immNone, 0, 0},
	{RefFunc, "ref.func", immIndex, 0, 0},
	{I32TruncSatF32S, "i32.trunc_sat_f32_s", immNone, 0, 0},
	{I32TruncSatF32U, "i32.trunc_sat_f32_u", immNone, 0, 0},
	{I32TruncSatF64S, "i32.trunc_sat_f64_s", immNone, 0, 0},
	{I32TruncSatF64U, "i32.trunc_sat_f64_u", immNone, 0, 0},
	{I64TruncSatF32S, "i64.trunc_sat_f32_s", immNone, 0, 0},
	{I64TruncSatF32U, "i64.trunc_sat_f32_u", immNone, 0, 0},
	{I64TruncSatF64S, "i64.trunc_sat_f64_s", immNone, 0, 0},
	{I64TruncSatF64U, "i64.trunc_sat_f64_u", immNone, 0, 0},
	{MemoryInit, "memory.init", immIndices, 0, 0},
	{DataDrop, "data.drop", immIndex, 0, 0},
	{MemoryCopy, "memory.copy", immIndices, 0, 0},
	{MemoryFill, "memory.fill", immIndex, 0, 0},
	{TableInit, "table.init", immIndices, 0, 0},
	{ElemDrop, "elem.drop", immIndex, 0, 0},
	{TableCopy, "table.copy", immIndices, 0, 0},
	{TableGrow, "table.grow", immIndex, 0, 0},
	{TableSize, "table.size", immIndex, 0, 0},
	{TableFill, "table.fill", immIndex, 0, 0},
	{V128Load, "v128.load", immMemory, 4, 0},
	{V128Load8x8S, "v128.load8x8_s", immMemory, 3, 0},
	{V128Load8x8U, "v128.load8x8_u", immMemory, 3, 0},
	{V128Load16x4S, "v128.load16x4_s", immMemory, 3, 0},
	{V128Load16x4U, "v128.load16x4_u", immMemory, 3, 0},
	{V128Load32x2S, "v128.load32x2_s", immMemory, 3, 0},
	{V128Load32x2U, "v128.load32x2_u", immMemory, 3, 0},
	{V128Load8Splat, "v128.load8_splat", immMemory, 0, 0},
	{V128Load16Splat, "v128.load16_splat", immMemory, 1, 0},
	{V128Load32Splat, "v128.load32_splat", immMemory, 2, 0},
	{V128Load64Splat, "v128.load64_splat", immMemory, 3, 0},
	{V128Store, "v128.store", immMemory, 4, 0},
	{V128Const, "v128.const", immConst, 0, 0},
	{I8x16Shuffle, "i8x16.shuffle", immShuffle, 0, 0},
	{I8x16Swizzle, "i8x16.swizzle", immNone, 0, 0},
	{I8x16Splat, "i8x16.splat", immNone, 0, 0},
	{I16x8Splat, "i16x8.splat", immNone, 0, 0},
	{I32x4Splat, "i32x4.splat", immNone, 0, 0},
	{I64x2Splat, "i64x2.splat", immNone, 0, 0},
	{F32x4Splat, "f32x4.splat", immNone, 0, 0},
	{F64x2Splat, "f64x2.splat", immNone, 0, 0},
	{I8x16ExtractLaneS, "i8x16.extract_lane_s", immLane, 0, 16},
	{I8x16ExtractLaneU, "i8x16.extract_lane_u", immLane, 0, 16},
	{I8x16ReplaceLane, "i8x16.replace_lane", immLane, 0, 16},
	{I16x8ExtractLaneS, "i16x8.extract_lane_s", immLane, 0, 8},
	{I16x8ExtractLaneU, "i16x8.extract_lane_u", immLane, 0, 8},
	{I16x8ReplaceLane, "i16x8.replace_lane", immLane, 0, 8},
	{I32x4ExtractLane, "i32x4.extract_lane", immLane, 0, 4},
	{I32x4ReplaceLane, "i32x4.replace_lane", immLane, 0, 4},
	{I64x2ExtractLane, "i64x2.extract_lane", immLane, 0, 2},
	{I64x2ReplaceLane, "i64x2.replace_lane", immLane, 0, 2},
	{F32x4ExtractLane, "f32x4.extract_lane", immLane, 0, 4},
	{F32x4ReplaceLane, "f32x4.replace_lane", immLane, 0, 4},
	{F64x2ExtractLane, "f64x2.extract_lane", immLane, 0, 2},
	{F64x2ReplaceLane, "f64x2.replace_lane", immLane, 0, 2},
	{I8x16Eq, "i8x16.eq", immNone, 0, 0},
	{I8x16Ne, "i8x16.ne", immNone, 0, 0},
	{I8x16LtS, "i8x16.lt_s", immNone, 0, 0},
	{I8x16LtU, "i8x16.lt_u", immNone, 0, 0},
	{I8x16GtS, "i8x16.gt_s", immNone, 0, 0},
	{I8x16GtU, "i8x16.gt_u", immNone, 0, 0},
	{I8x16LeS, "i8x16.le_s", immNone, 0, 0},
	{I8x16LeU, "i8x16.le_u", immNone, 0, 0},
	{I8x16GeS, "i8x16.ge_s", immNone, 0, 0},
	{I8x16GeU, "i8x16.ge_u", immNone, 0, 0},
	{I16x8Eq, "i16x8.eq", immNone, 0, 0},
	{I16x8Ne, "i16x8.ne", immNone, 0, 0},
	{I16x8LtS, "i16x8.lt_s", immNone, 0, 0},
	{I16x8LtU, "i16x8.lt_u", immNone, 0, 0},
	{I16x8GtS, "i16x8.gt_s", immNone, 0, 0},
	{I16x8GtU, "i16x8.gt_u", immNone, 0, 0},
	{I16x8LeS, "i16x8.le_s", immNone, 0, 0},
	{I16x8LeU, "i16x8.le_u", immNone, 0, 0},
	{I16x8GeS, "i16x8.ge_s", immNone, 0, 0},
	{I16x8GeU, "i16x8.ge_u", immNone, 0, 0},
	{I32x4Eq, "i32x4.eq", immNone, 0, 0},
	{I32x4Ne, "i32x4.ne", immNone, 0, 0},
	{I32x4LtS, "i32x4.lt_s", immNone, 0, 0},
	{I32x4LtU, "i32x4.lt_u", immNone, 0, 0},
	{I32x4GtS, "i32x4.gt_s", immNone, 0, 0},
	{I32x4GtU, "i32x4.gt_u", immNone, 0, 0},
	{I32x4LeS, "i32x4.le_s", immNone, 0, 0},
	{I32x4LeU, "i32x4.le_u", immNone, 0, 0},
	{I32x4GeS, "i32x4.ge_s", immNone, 0, 0},
	{I32x4GeU, "i32x4.ge_u", immNone, 0, 0},
	{F32x4Eq, "f32x4.eq", immNone, 0, 0},
	{F32x4Ne, "f32x4.ne", immNone, 0, 0},
	{F32x4Lt, "f32x4.lt", immNone, 0, 0},
	{F32x4Gt, "f32x4.gt", immNone, 0, 0},
	{F32x4Le, "f32x4.le", immNone, 0, 0},
	{F32x4Ge, "f32x4.ge", immNone, 0, 0},
	{F64x2Eq, "f64x2.eq", immNone, 0, 0},
	{F64x2Ne, "f64x2.ne", immNone, 0, 0},
	{F64x2Lt, "f64x2.lt", immNone, 0, 0},
	{F64x2Gt, "f64x2.gt", immNone, 0, 0},
	{F64x2Le, "f64x2.le", immNone, 0, 0},
	{F64x2Ge, "f64x2.ge", immNone, 0, 0},
	{V128Not, "v128.not", immNone, 0, 0},
	{V128And, "v128.and", immNone, 0, 0},
	{V128Andnot, "v128.andnot", immNone, 0, 0},
	{V128Or, "v128.or", immNone, 0, 0},
	{V128Xor, "v128.xor", immNone, 0, 0},
	{V128Bitselect, "v128.bitselect", immNone, 0, 0},
	{V128AnyTrue, "v128.any_true", immNone, 0, 0},
	{V128Load8Lane, "v128.load8_lane", immMemoryLane, 0, 16},
	{V128Load16Lane, "v128.load16_lane", immMemoryLane, 1, 8},
	{V128Load32Lane, "v128.load32_lane", immMemoryLane, 2, 4},
	{V128Load64Lane, "v128.load64_lane", immMemoryLane, 3, 2},
	{V128Store8Lane, "v128.store8_lane", immMemoryLane, 0, 16},
	{V128Store16Lane, "v128.store16_lane", immMemoryLane, 1, 8},
	{V128Store32Lane, "v128.store32_lane", immMemoryLane, 2, 4},
	{V128Store64Lane, "v128.store64_lane", immMemoryLane, 3, 2},
	{V128Load32Zero, "v128.load32_zero", immMemory, 2, 0},
	{V128Load64Zero, "v128.load64_zero", immMemory, 3, 0},
	{F32x4DemoteF64x2Zero, "f32x4.demote_f64x2_zero", immNone, 0, 0},
	{F64x2PromoteLowF32x4, "f64x2.promote_low_f32x4", immNone, 0, 0},
	{I8x16Abs, "i8x16.abs", immNone, 0, 0},
	{I8x16Neg, "i8x16.neg", immNone, 0, 0},
	{I8x16Popcnt, "i8x16.popcnt", immNone, 0, 0},
	{I8x16AllTrue, "i8x16.all_true", immNone, 0, 0},
	{I8x16Bitmask, "i8x16.bitmask", immNone, 0, 0},
	{I8x16NarrowI16x8S, "i8x16.narrow_i16x8_s", immNone, 0, 0},
	{I8x16NarrowI16x8U, "i8x16.narrow_i16x8_u", immNone, 0, 0},
	{F32x4Ceil, "f32x4.ceil", immNone, 0, 0},
	{F32x4Floor, "f32x4.floor", immNone, 0, 0},
	{F32x4Trunc, "f32x4.trunc", immNone, 0, 0},
	{F32x4Nearest, "f32x4.nearest", immNone, 0, 0},
	{I8x16Shl, "i8x16.shl", immNone, 0, 0},
	{I8x16ShrS, "i8x16.shr_s", immNone, 0, 0},
	{I8x16ShrU, "i8x16.shr_u", immNone, 0, 0},
	{I8x16Add, "i8x16.add", immNone, 0, 0},
	{I8x16AddSatS, "i8x16.add_sat_s", immNone, 0, 0},
	{I8x16AddSatU, "i8x16.add_sat_u", immNone, 0, 0},
	{I8x16Sub, "i8x16.sub", immNone, 0, 0},
	{I8x16SubSatS, "i8x16.sub_sat_s", immNone, 0, 0},
	{I8x16SubSatU, "i8x16.sub_sat_u", immNone, 0, 0},
	{F64x2Ceil, "f64x2.ceil", immNone, 0, 0},
	{F64x2Floor, "f64x2.floor", immNone, 0, 0},
	{I8x16MinS, "i8x16.min_s", immNone, 0, 0},
	{I8x16MinU, "i8x16.min_u", immNone, 0, 0},
	{I8x16MaxS, "i8x16.max_s", immNone, 0, 0},
	{I8x16MaxU, "i8x16.max_u", immNone, 0, 0},
	{F64x2Trunc, "f64x2.trunc", immNone, 0, 0},
	{I8x16AvgrU, "i8x16.avgr_u", immNone, 0, 0},
	{I16x8ExtaddPairwiseI8x16S, "i16x8.extadd_pairwise_i8x16_s", immNone, 0, 0},
	{I16x8ExtaddPairwiseI8x16U, "i16x8.extadd_pairwise_i8x16_u", immNone, 0, 0},
	{I32x4ExtaddPairwiseI16x8S, "i32x4.extadd_pairwise_i16x8_s", immNone, 0, 0},
	{I32x4ExtaddPairwiseI16x8U, "i32x4.extadd_pairwise_i16x8_u", immNone, 0, 0},
	{I16x8Abs, "i16x8.abs", immNone, 0, 0},
	{I16x8Neg, "i16x8.neg", immNone, 0, 0},
	{I16x8Q15mulrSatS, "i16x8.q15mulr_sat_s", immNone, 0, 0},
	{I16x8AllTrue, "i16x8.all_true", immNone, 0, 0},
	{I16x8Bitmask, "i16x8.bitmask", immNone, 0, 0},
	{I16x8NarrowI32x4S, "i16x8.narrow_i32x4_s", immNone, 0, 0},
	{I16x8NarrowI32x4U, "i16x8.narrow_i32x4_u", immNone, 0, 0},
	{I16x8ExtendLowI8x16S, "i16x8.extend_low_i8x16_s", immNone, 0, 0},
	{I16x8ExtendHighI8x16S, "i16x8.extend_high_i8x16_s", immNone, 0, 0},
	{I16x8ExtendLowI8x16U, "i16x8.extend_low_i8x16_u", immNone, 0, 0},
	{I16x8ExtendHighI8x16U, "i16x8.extend_high_i8x16_u", immNone, 0, 0},
	{I16x8Shl, "i16x8.shl", immNone, 0, 0},
	{I16x8ShrS, "i16x8.shr_s", immNone, 0, 0},
	{I16x8ShrU, "i16x8.shr_u", immNone, 0, 0},
	{I16x8Add, "i16x8.add", immNone, 0, 0},
	{I16x8AddSatS, "i16x8.add_sat_s", immNone, 0, 0},
	{I16x8AddSatU, "i16x8.add_sat_u", immNone, 0, 0},
	{I16x8Sub, "i16x8.sub", immNone, 0, 0},
	{I16x8SubSatS, "i16x8.sub_sat_s", immNone, 0, 0},
	{I16x8SubSatU, "i16x8.sub_sat_u", immNone, 0, 0},
	{F64x2Nearest, "f64x2.nearest", immNone, 0, 0},
	{I16x8Mul, "i16x8.mul", immNone, 0, 0},
	{I16x8MinS, "i16x8.min_s", immNone, 0, 0},
	{I16x8MinU, "i16x8.min_u", immNone, 0, 0},
	{I16x8MaxS, "i16x8.max_s", immNone, 0, 0},
	{I16x8MaxU, "i16x8.max_u", immNone, 0, 0},
	{I16x8AvgrU, "i16x8.avgr_u", immNone, 0, 0},
	{I16x8ExtmulLowI8x16S, "i16x8.extmul_low_i8x16_s", immNone, 0, 0},
	{I16x8ExtmulHighI8x16S, "i16x8.extmul_high_i8x16_s", immNone, 0, 0},
	{I16x8ExtmulLowI8x16U, "i16x8.extmul_low_i8x16_u", immNone, 0, 0},
	{I16x8ExtmulHighI8x16U, "i16x8.extmul_high_i8x16_u", immNone, 0, 0},
	{I32x4Abs, "i32x4.abs", immNone, 0, 0},
	{I32x4Neg, "i32x4.neg", immNone, 0, 0},
	{I32x4AllTrue, "i32x4.all_true", immNone, 0, 0},
	{I32x4Bitmask, "i32x4.bitmask", immNone, 0, 0},
	{I32x4ExtendLowI16x8S, "i32x4.extend_low_i16x8_s", immNone, 0, 0},
	{I32x4ExtendHighI16x8S, "i32x4.extend_high_i16x8_s", immNone, 0, 0},
	{I32x4ExtendLowI16x8U, "i32x4.extend_low_i16x8_u", immNone, 0, 0},
	{I32x4ExtendHighI16x8U, "i32x4.extend_high_i16x8_u", immNone, 0, 0},
	{I32x4Shl, "i32x4.shl", immNone, 0, 0},
	{I32x4ShrS, "i32x4.shr_s", immNone, 0, 0},
	{I32x4ShrU, "i32x4.shr_u", immNone, 0, 0},
	{I32x4Add, "i32x4.add", immNone, 0, 0},
	{I32x4Sub, "i32x4.sub", immNone, 0, 0},
	{I32x4Mul, "i32x4.mul", immNone, 0, 0},
	{I32x4MinS, "i32x4.min_s", immNone, 0, 0},
	{I32x4MinU, "i32x4.min_u", immNone, 0, 0},
	{I32x4MaxS, "i32x4.max_s", immNone, 0, 0},
	{I32x4MaxU, "i32x4.max_u", immNone, 0, 0},
	{I32x4DotI16x8S, "i32x4.dot_i16x8_s", immNone, 0, 0},
	{I32x4ExtmulLowI16x8S, "i32x4.extmul_low_i16x8_s", immNone, 0, 0},
	{I32x4ExtmulHighI16x8S, "i32x4.extmul_high_i16x8_s", immNone, 0, 0},
	{I32x4ExtmulLowI16x8U, "i32x4.extmul_low_i16x8_u", immNone, 0, 0},
	{I32x4ExtmulHighI16x8U, "i32x4.extmul_high_i16x8_u", immNone, 0, 0},
	{I64x2Abs, "i64x2.abs", immNone, 0, 0},
	{I64x2Neg, "i64x2.neg", immNone, 0, 0},
	{I64x2AllTrue, "i64x2.all_true", immNone, 0, 0},
	{I64x2Bitmask, "i64x2.bitmask", immNone, 0, 0},
	{I64x2ExtendLowI32x4S, "i64x2.extend_low_i32x4_s", immNone, 0, 0},
	{I64x2ExtendHighI32x4S, "i64x2.extend_high_i32x4_s", immNone, 0, 0},
	{I64x2ExtendLowI32x4U, "i64x2.extend_low_i32x4_u", immNone, 0, 0},
	{I64x2ExtendHighI32x4U, "i64x2.extend_high_i32x4_u", immNone, 0, 0},
	{I64x2Shl, "i64x2.shl", immNone, 0, 0},
	{I64x2ShrS, "i64x2.shr_s", immNone, 0, 0},
	{I64x2ShrU, "i64x2.shr_u", immNone, 0, 0},
	{I64x2Add, "i64x2.add", immNone, 0, 0},
	{I64x2Sub, "i64x2.sub", immNone, 0, 0},
	{I64x2Mul, "i64x2.mul", immNone, 0, 0},
	{I64x2Eq, "i64x2.eq", immNone, 0, 0},
	{I64x2Ne, "i64x2.ne", immNone, 0, 0},
	{I64x2LtS, "i64x2.lt_s", immNone, 0, 0},
	{I64x2GtS, "i64x2.gt_s", immNone, 0, 0},
	{I64x2LeS, "i64x2.le_s", immNone, 0, 0},
	{I64x2GeS, "i64x2.ge_s", immNone, 0, 0},
	{I64x2ExtmulLowI32x4S, "i64x2.extmul_low_i32x4_s", immNone, 0, 0},
	{I64x2ExtmulHighI32x4S, "i64x2.extmul_high_i32x4_s", immNone, 0, 0},
	{I64x2ExtmulLowI32x4U, "i64x2.extmul_low_i32x4_u", immNone, 0, 0},
	{I64x2ExtmulHighI32x4U, "i64x2.extmul_high_i32x4_u", immNone, 0, 0},
	{F32x4Abs, "f32x4.abs", immNone, 0, 0},
	{F32x4Neg, "f32x4.neg", immNone, 0, 0},
	{F32x4Sqrt, "f32x4.sqrt", immNone, 0, 0},
	{F32x4Add, "f32x4.add", immNone, 0, 0},
	{F32x4Sub, "f32x4.sub", immNone, 0, 0},
	{F32x4Mul, "f32x4.mul", immNone, 0, 0},
	{F32x4Div, "f32x4.div", immNone, 0, 0},
	{F32x4Min, "f32x4.min", immNone, 0, 0},
	{F32x4Max, "f32x4.max", immNone, 0, 0},
	{F32x4Pmin, "f32x4.pmin", immNone, 0, 0},
	{F32x4Pmax, "f32x4.pmax", immNone, 0, 0},
	{F64x2Abs, "f64x2.abs", immNone, 0, 0},
	{F64x2Neg, "f64x2.neg", immNone, 0, 0},
	{F64x2Sqrt, "f64x2.sqrt", immNone, 0, 0},
	{F64x2Add, "f64x2.add", immNone, 0, 0},
	{F64x2Sub, "f64x2.sub", immNone, 0, 0},
	{F64x2Mul, "f64x2.mul", immNone, 0, 0},
	{F64x2Div, "f64x2.div", immNone, 0, 0},
	{F64x2Min, "f64x2.min", immNone, 0, 0},
	{F64x2Max, "f64x2.max", immNone, 0, 0},
	{F64x2Pmin, "f64x2.pmin", immNone, 0, 0},
	{F64x2Pmax, "f64x2.pmax", immNone, 0, 0},
	{I32x4TruncSatF32x4S, "i32x4.trunc_sat_f32x4_s", immNone, 0, 0},
	{I32x4TruncSatF32x4U, "i32x4.trunc_sat_f32x4_u", immNone, 0, 0},
	{F32x4ConvertI32x4S, "f32x4.convert_i32x4_s", immNone, 0, 0},
	{F32x4ConvertI32x4U, "f32x4.convert_i32x4_u", immNone, 0, 0},
	{I32x4TruncSatF64x2SZero, "i32x4.trunc_sat_f64x2_s_zero", immNone, 0, 0},
	{I32x4TruncSatF64x2UZero, "i32x4.trunc_sat_f64x2_u_zero", immNone, 0, 0},
	{F64x2ConvertLowI32x4S, "f64x2.convert_low_i32x4_s", immNone, 0, 0},
	{F64x2ConvertLowI32x4U, "f64x2.convert_low_i32x4_u", immNone, 0, 0},
	{I8x16RelaxedSwizzle, "i8x16.relaxed_swizzle", immNone, 0, 0},
	{I32x4RelaxedTruncF32x4S, "i32x4.relaxed_trunc_f32x4_s", immNone, 0, 0},
	{I32x4RelaxedTruncF32x4U, "i32x4.relaxed_trunc_f32x4_u", immNone, 0, 0},
	{I32x4RelaxedTruncF64x2SZero, "i32x4.relaxed_trunc_f64x2_s_zero", immNone, 0, 0},
	{I32x4RelaxedTruncF64x2UZero, "i32x4.relaxed_trunc_f64x2_u_zero", immNone, 0, 0},
	{F32x4RelaxedMadd, "f32x4.relaxed_madd", immNone, 0, 0},
	{F32x4RelaxedNmadd, "f32x4.relaxed_nmadd", immNone, 0, 0},
	{F64x2RelaxedMadd, "f64x2.relaxed_madd", immNone, 0, 0},
	{F64x2RelaxedNmadd, "f64x2.relaxed_nmadd", immNone, 0, 0},
	{I8x16RelaxedLaneselect, "i8x16.relaxed_laneselect", immNone, 0, 0},
	{I16x8RelaxedLaneselect, "i16x8.relaxed_laneselect", immNone, 0, 0},
	{I32x4RelaxedLaneselect, "i32x4.relaxed_laneselect", immNone, 0, 0},
	{I64x2RelaxedLaneselect, "i64x2.relaxed_laneselect", immNone, 0, 0},
	{F32x4RelaxedMin, "f32x4.relaxed_min", immNone, 0, 0},
	{F32x4RelaxedMax, "f32x4.relaxed_max", immNone, 0, 0},
	{F64x2RelaxedMin, "f64x2.relaxed_min", immNone, 0, 0},
	{F64x2RelaxedMax, "f64x2.relaxed_max", immNone, 0, 0},
	{I16x8RelaxedQ15mulrS, "i16x8.relaxed_q15mulr_s", immNone, 0, 0},
	{I16x8RelaxedDotI8x16I7x16S, "i16x8.relaxed_dot_i8x16_i7x16_s", immNone, 0, 0},
	{I32x4RelaxedDotI8x16I7x16AddS, "i32x4.relaxed_dot_i8x16_i7x16_add_s", immNone, 0, 0},
}
