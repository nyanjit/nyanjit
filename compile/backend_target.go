package compile

import (
	"errors"
	"fmt"
	"runtime"
	"slices"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/cpuprofile"
	"github.com/nyanjit/nyanjit/backend/machine"
)

func targetArchitecture(options compileOptions) string {
	if options.Architecture != "" {
		return options.Architecture
	}
	if !nativeHost() {
		return ""
	}
	return runtime.GOARCH
}

// nativeHost reports whether this host's OS runs generated code: Linux, and
// darwin on arm64 (experimental).
func nativeHost() bool {
	return runtime.GOOS == "linux" || runtime.GOOS == "darwin" && runtime.GOARCH == "arm64"
}

func validateEmissionTarget(options compileOptions, kind emissionKind) error {
	// A native emission of the target's own CPU profile was validated
	// against the host when the target resolved.
	if t := options.target; t != nil && t.native && kind.native() && (options.cpuBound || t.resolvedFor(options)) {
		return nil
	}
	_, err := emissionCPU(options, kind)
	return err
}

func emissionCPU(options compileOptions, kind emissionKind) (abi.ResolvedCPU, error) {
	architecture := targetArchitecture(options)
	switch architecture {
	case "amd64", "386", "arm64", "riscv64", "ppc64le", "loong64", "ebpf", "wasm":
	default:
		return abi.ResolvedCPU{}, unsupportedf("unknown emission architecture %q", architecture)
	}
	if kind.native() && (!nativeHost() || architecture != runtime.GOARCH) {
		return abi.ResolvedCPU{}, fmt.Errorf("native emission requires the host architecture on Linux or darwin/arm64: %w", ErrUnsupported)
	}
	requested, err := resolveCPUProfile(options)
	if err != nil {
		if errors.Is(err, ErrCPUUnsupported) {
			return abi.ResolvedCPU{}, err
		}
		return abi.ResolvedCPU{}, fmt.Errorf("invalid CPU profile: %w: %w", err, ErrInvalidFunction)
	}
	if kind.native() {
		if err := validateResolvedCPUCompatibility(requested, compilerHostCPU); err != nil {
			return abi.ResolvedCPU{}, err
		}
	}
	return requested, nil
}

func validateCPUCompatibility(requested, host abi.CPUProfile) error {
	if !host.Supports(requested) {
		return fmt.Errorf("requested CPU %s/%v exceeds verified host %s/%v: %w", requested.Level, requested.Extensions, host.Level, host.Extensions, ErrCPUUnsupported)
	}
	return nil
}

func newMachineTarget(options compileOptions) machineTarget {
	switch targetArchitecture(options) {
	case "amd64":
		return newAMD64MachineTarget(options)
	case "arm64":
		return newARM64MachineTarget(options)
	case "386":
		return newI386MachineTarget(options)
	case "loong64":
		return newLoong64MachineTarget(options)
	case "riscv64":
		return newRISCV64MachineTarget(options)
	case "ppc64le":
		return newPPC64MachineTarget(options)
	case "ebpf":
		return newEBPFMachineTarget(options)
	default:
		return nil
	}
}

func newMachineEmitter(options compileOptions, scratch ...*compileScratch) machineEmitter {
	return newMachineEmitterIn(new(physicalEmitter), options, scratch...)
}

// newMachineEmitterIn builds the target's emitter in e, overwriting every
// field, so callers can supply the storage.
func newMachineEmitterIn(e *physicalEmitter, options compileOptions, scratch ...*compileScratch) machineEmitter {
	switch targetArchitecture(options) {
	case "amd64":
		initAMD64MachineEmitter(e, options)
	case "arm64":
		initARM64MachineEmitter(e, options)
	case "386":
		initI386MachineEmitter(e, options)
	case "loong64":
		initLoong64MachineEmitter(e, options)
	case "riscv64":
		initRISCV64MachineEmitter(e, options)
	case "ppc64le":
		if !initPPC64MachineEmitter(e, options) {
			return nil
		}
	case "ebpf":
		initEBPFMachineEmitter(e, options)
	default:
		return nil
	}
	e.harden = options.Harden
	e.embedTables = options.external
	switch targetArchitecture(options) {
	case "arm64", "amd64", "386":
		e.directCalls = options.pcRelativeSymbols
	case "ebpf":
		// Every eBPF call is direct: there is no call through an address.
		e.directCalls = true
	}
	e.withholdPreserved = options.withholdPreserved
	if len(scratch) > 0 {
		e.attachScratch(scratch[0])
	}
	return e
}

// attachScratch gives e a stream from scratch's workspace, when scratch is
// not nil.
func (e *physicalEmitter) attachScratch(scratch *compileScratch) {
	if scratch != nil {
		e.stream = scratch.machine.Stream(machine.StreamOptions{Size: e.size, ModifiedFlags: e.modifiedFlags, FlagFacts: e.flagFacts})
	}
}

// shareAsTemplate prepares a new emitter, before its first use, to be
// copied: an append to a copy's save lists then reallocates instead of
// writing into the lists the copies share.
func (e *physicalEmitter) shareAsTemplate() {
	e.entrySaves = slices.Clip(e.entrySaves)
	e.entryFloatSaves = slices.Clip(e.entryFloatSaves)
	e.entryResources = slices.Clip(e.entryResources)
	e.allocatedSaves = slices.Clip(e.allocatedSaves)
	e.entryMoves = slices.Clip(e.entryMoves)
	e.floatResult = slices.Clip(e.floatResult)
	e.literalArena = slices.Clip(e.literalArena)
}

func newMachineAssembler(options compileOptions, kind emissionKind) machineAssembler {
	switch targetArchitecture(options) {
	case "amd64":
		return newAMD64MachineAssembler(options, kind)
	case "arm64":
		return newARM64MachineAssembler(options, kind)
	case "386":
		return newI386MachineAssembler(options, kind)
	case "loong64":
		return newLoong64MachineAssembler(options, kind)
	case "riscv64":
		return newRISCV64MachineAssembler(options, kind)
	case "ppc64le":
		return newPPC64MachineAssembler(options, kind)
	case "ebpf":
		return newEBPFMachineAssembler(options, kind)
	default:
		return nil
	}
}

func resolveCPUProfile(options compileOptions) (abi.ResolvedCPU, error) {
	if options.cpuBound {
		return options.target.cpu, nil
	}
	if t := options.target; t != nil && t.resolvedFor(options) {
		return t.cpu, nil
	}
	arch := targetArchitecture(options)
	requested := options.CPU
	if requested.Level == "" && len(requested.Extensions) == 0 && options.Architecture == "" && arch != "ppc64le" {
		requested = compilerHostCPU
	}
	// An explicitly requested SIMD extension is also a minimum CPU contract.
	// Default SIMD detection never adds an extension absent from this profile.
	carryless := ""
	switch arch {
	case "amd64", "386":
		carryless = "pclmulqdq"
	case "arm64":
		carryless = "pmull"
	}
	if carryless != "" && slices.Contains(options.Features, carryless) && !requested.Has(carryless) {
		requested.Extensions = append(append([]string(nil), requested.Extensions...), carryless)
	}
	if arch == "loong64" {
		for _, feature := range options.Features {
			if feature != "lsx" && feature != "lasx" {
				continue
			}
			if options.CPU.Level != "" || len(options.CPU.Extensions) != 0 {
				profile, err := requested.Resolved(arch)
				if err != nil {
					return abi.ResolvedCPU{}, err
				}
				if !profile.Has(feature) {
					return abi.ResolvedCPU{}, fmt.Errorf("SIMD feature %q exceeds CPU profile %s/%v: %w", feature, profile.Level(), profile.AppendExtensions(nil), ErrCPUUnsupported)
				}
			}
			if !requested.Has(feature) {
				requested.Extensions = append(append([]string(nil), requested.Extensions...), feature)
			}
		}
	}
	return requested.Resolved(arch)
}
func resolvedCPU(options compileOptions) abi.CPUProfile { p, _ := resolveCPU(options); return p }

// Host detection is process-invariant. Keep its detached snapshot private.
var compilerHostCPU = cpuprofile.Host()

func resolveCPU(options compileOptions) (abi.CPUProfile, error) {
	p, err := resolveCPUProfile(options)
	return p.Profile(), err
}
func resolvedFeatures(options compileOptions) abi.ResolvedCPU {
	if options.cpuBound {
		return options.target.cpu
	}
	p, _ := resolveCPUProfile(options)
	return p
}
func reportCPU(options compileOptions) abi.CPUProfile { return resolvedCPU(options) }

func validateResolvedCPUCompatibility(requested abi.ResolvedCPU, host abi.CPUProfile) error {
	compatible := host.Supports(abi.CPUProfile{Level: requested.Level()})
	for extension := range requested.Extensions() {
		if !host.Has(extension) {
			compatible = false
			break
		}
	}
	if !compatible {
		return fmt.Errorf("requested CPU %s/%v exceeds verified host %s/%v: %w", requested.Level(), requested.AppendExtensions(nil), host.Level, host.Extensions, ErrCPUUnsupported)
	}
	return nil
}
