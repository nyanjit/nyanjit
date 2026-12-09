package compile

import (
	"reflect"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/backend/goregister"
	"github.com/moriyoshi/nyanjit/backend/machine"
)

// emissionTemplate is a unit's encoded body: bytes, relocations, the report
// and the Go unwind table for managed frames. Callers must not mutate it.
type emissionTemplate struct {
	Bytes       []byte
	Report      abi.EmissionReport
	Relocations []machine.Relocation
	goUnwind    goUnwindInfo
}

func newExecutableTemplate(emission emissionTemplate, report abi.Report, arity int, paramBits []uint8, parameterTypes []reflect.Type, finalizers backend.Finalizers, flavor abi.Flavor, foreign, goManaged, external bool, targets []execution.GoCallTarget, signatures [][][]uint64, pointerLive, harden bool) *execution.Template {
	info := emission.goUnwind
	argBytes := 0
	if emission.Report.Architecture == "386" && flavor == abi.Go {
		// Go's ABI0 frame: the packed arguments and the results, one
		// result in its two-word slot (go386Offsets).
		sig := emission.Report.Signature
		params := make([]uint8, len(sig.Params))
		for k, w := range sig.Params {
			params[k] = w.Bits
		}
		results := []uint8{64}
		if len(sig.Results) > 1 {
			results = make([]uint8, len(sig.Results))
			for k, w := range sig.Results {
				results[k] = w.Bits
			}
		}
		_, _, argBytes = go386Offsets(params, results, nil, nil)
		if entryArgumentWords(emission.Report, arity) < 0 {
			argBytes = -1
		}
	}
	return execution.NewTemplateWithResolver(emission.Bytes, report, emission.Relocations, execution.CodeOptions{
		Harden: harden, GoCallTargets: targets, Signature: emission.Report.Signature, WorkspaceBytes: emission.Report.WorkspaceBytes,
		ABI: flavor, Foreign: foreign, GoManaged: goManaged, External: external,
		ParameterTypes: parameterTypes, StackBytes: emission.Report.StackBytes + emission.Report.CallStackBytes,
		Finalizers: finalizers,
	}, goregister.Frame{
		Name: "nyanjit.generated", CodeBytes: info.CodeBytes,
		FrameBytes: info.FrameBytes, ArgBytes: argBytes, SP: info.SP, PointerFree: goManaged, Splittable: goManaged && splitPrologues,
		AsyncSafe: info.AsyncSafe,
	}, goCallSignatureBindings(resolveMathBindings, signatures, pointerLive))
}

// entryArgumentWords counts the native words of the entry parameters. Only
// 386 splits a parameter across words; the reported layout is authoritative.
// A missing layout yields -1, which NewCode rejects at Bind.
func entryArgumentWords(report abi.EmissionReport, arity int) int {
	if report.Architecture != "386" {
		return arity
	}
	if len(report.ArgumentLocations) != arity {
		return -1
	}
	words := 0
	for _, location := range report.ArgumentLocations {
		words += len(location.Words)
	}
	return words
}
