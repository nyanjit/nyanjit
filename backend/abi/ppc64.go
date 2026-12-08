package abi

import (
	"encoding/binary"
	"strconv"
)

// PPC64FrameLayout describes fixed fields relative to the appropriate stack
// pointer. C LR saves belong to the caller's linkage area; Go saves LR in the
// generated function's own frame. Outgoing arguments and spills are additional.
type PPC64FrameLayout struct {
	Alignment, FixedBytes                int
	ReturnAddressOffset, ConditionOffset int
	TOCOffset, ParameterOffset           int
	BackChain                            bool
}

// PPC64Profile is a resolved entry/call convention. It is portable: creating
// or querying a profile never depends on the executing host architecture.
type PPC64Profile struct {
	architecture string
	flavor       Flavor
}

// NewPPC64Profile resolves a convention for ppc64le. C profiles use ELFv2;
// Go profiles use ABIInternal. Big-endian ppc64 is not supported.
func NewPPC64Profile(architecture string, flavor Flavor) (PPC64Profile, error) {
	if architecture != "ppc64le" {
		return PPC64Profile{}, ErrUnsupported
	}
	if flavor != C && flavor != Go {
		return PPC64Profile{}, ErrUnsupportedABI
	}
	return PPC64Profile{architecture: architecture, flavor: flavor}, nil
}

func (profile PPC64Profile) valid() bool {
	_, err := NewPPC64Profile(profile.architecture, profile.flavor)
	return err == nil
}

// Architecture returns the Go target name.
func (profile PPC64Profile) Architecture() string { return profile.architecture }

// Flavor returns the entry or call convention selected by this profile.
func (profile PPC64Profile) Flavor() Flavor { return profile.flavor }

// ByteOrder returns the target's native representation rather than the host's.
func (profile PPC64Profile) ByteOrder() binary.ByteOrder { return binary.LittleEndian }

// Frame returns the linkage layout used when a frame is required.
func (profile PPC64Profile) Frame() PPC64FrameLayout {
	if profile.flavor == Go {
		return PPC64FrameLayout{Alignment: 8, FixedBytes: 32, ReturnAddressOffset: 0,
			ConditionOffset: 8, TOCOffset: 24, ParameterOffset: 32}
	}
	return PPC64FrameLayout{Alignment: 16, FixedBytes: 32, ReturnAddressOffset: 16,
		ConditionOffset: 8, TOCOffset: 24, ParameterOffset: 32, BackChain: true}
}

func (profile PPC64Profile) argumentRegisters() []string {
	registers := []string{"R3", "R4", "R5", "R6", "R7", "R8", "R9", "R10"}
	if profile.flavor == Go {
		registers = append(registers, "R14", "R15", "R16", "R17")
	}
	return registers
}

// ClassifyEntry assigns the words of sig to entry locations, as the
// package's ClassifyEntry does. The portable Go profile covers all twelve
// ABIInternal integer registers; execution boundaries may impose a smaller
// supported arity.
func (profile PPC64Profile) ClassifyEntry(sig Signature) (EntryLayout, error) {
	if !profile.valid() {
		return EntryLayout{}, ErrInvalidSpec
	}
	return profile.classifyEntry(sig, len(profile.argumentRegisters()))
}

func (profile PPC64Profile) classifyEntry(sig Signature, maxArgs int) (EntryLayout, error) {
	if nativeWord(sig.Params) || nativeWord(sig.Results) {
		sig = resolveSignature(profile.architecture, sig)
	}
	return classifyEntry(profile.architecture, profile.flavor, sig, maxArgs, profile.argumentRegisters())
}

// PreflightCall reports conservative callee effects for a call with
// signature sig, as the package's PreflightCall does, without allocating a
// frame or scheduling preservation. System calls describe the raw Linux sc
// boundary.
func (profile PPC64Profile) PreflightCall(kind CallKind, sig Signature) (effect CallEffect, err error) {
	if !profile.valid() || kind != FunctionCall && kind != SystemCall {
		return CallEffect{}, ErrInvalidSpec
	}
	if kind == SystemCall && profile.flavor != C {
		return CallEffect{}, ErrUnsupportedABI
	}
	listed := sig
	if nativeWord(sig.Params) || nativeWord(sig.Results) {
		sig = resolveSignature(profile.architecture, sig)
	}
	registers := profile.argumentRegisters()
	limit := len(registers)
	if kind == SystemCall {
		limit = 6
	}
	arity := len(sig.Params)
	if arity > limit {
		return CallEffect{}, ErrBackendLimit
	}
	if err := validCallSignature(profile.architecture, CallSpec{Kind: kind, ABI: profile.flavor, Signature: sig}); err != nil {
		return CallEffect{}, err
	}
	effect = CallEffect{Architecture: profile.architecture, Kind: kind, ABI: profile.flavor,
		ArgumentRegisters: append([]string(nil), registers[:arity]...), FlagsClobbered: true,
		MayReadMemory: true, MayWriteMemory: true, Precision: EffectConservative}
	// finishEffect runs on the returned effect, whose Signature is the
	// one listed.
	defer func() {
		finishEffect(&effect, profile.architecture, sig)
		effect.Signature = listed.Clone()
	}()
	if kind == SystemCall {
		effect.NumberRegister = "R0"
		effect.ClobberedRegisters = []string{"R0", "R3", "R4", "R5", "R6", "R7", "R8", "R9", "R10", "R11", "R12"}
		effect.ClobberedSpecialRegisters = []string{"CR0", "XER"}
		effect.Precision = EffectPlatformGuaranteed
		return effect, nil
	}
	effect.RequiresCallStack, effect.StackAlignment = true, profile.Frame().Alignment
	effect.ClobberedRegisters = []string{"R0", "R2", "R3", "R4", "R5", "R6", "R7", "R8", "R9", "R10", "R11", "R12"}
	effect.ClobberedSpecialRegisters = []string{"LR", "CTR", "CR0", "CR1", "CR5", "CR6", "CR7", "XER", "FPSCR"}
	fpLimit, vectorLimit := 14, 20
	if profile.flavor == Go {
		// R0 is restored to zero at the boundary. R2 is conservatively
		// included to cover Go calls through dynamically linked entries.
		effect.ClobberedRegisters = effect.ClobberedRegisters[1:]
		for reg := 14; reg < 30; reg++ {
			effect.ClobberedRegisters = append(effect.ClobberedRegisters, "R"+strconv.Itoa(reg))
		}
		effect.ClobberedRegisters = append(effect.ClobberedRegisters, "R31")
		effect.ClobberedSpecialRegisters = []string{"LR", "CTR", "CR0", "CR1", "CR2", "CR3", "CR4", "CR5", "CR6", "CR7", "XER", "FPSCR"}
		fpLimit, vectorLimit = 32, 32
	}
	for reg := 0; reg < fpLimit; reg++ {
		effect.ClobberedFPRegisters = append(effect.ClobberedFPRegisters, "F"+strconv.Itoa(reg))
	}
	for reg := 0; reg < vectorLimit; reg++ {
		effect.ClobberedFPRegisters = append(effect.ClobberedFPRegisters, "V"+strconv.Itoa(reg))
	}
	return effect, nil
}
