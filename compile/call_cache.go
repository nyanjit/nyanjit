package compile

import (
	"sync"

	"github.com/moriyoshi/nyanjit/backend/abi"
)

// Call effects used by lowering are immutable. Public PreflightCall continues
// to return independent slices. Keep this cache bounded, without eviction.
type callPlanKey struct {
	architecture string
	kind         abi.CallKind
	abi          abi.Flavor
	count        int
	wide         uint16
	floats       floatPassing
}

var callPlans = struct {
	sync.RWMutex
	values map[callPlanKey]abi.CallEffect
}{values: make(map[callPlanKey]abi.CallEffect)}

func cachedCallEffect(spec abi.CallSpec) (abi.CallEffect, error) {
	// Lowering's specs (callSpec) list WordUnsigned and WordFloat words of
	// 64 bits, or of their native words' width on 386, and one result word;
	// the key covers exactly those.
	sig := spec.Signature
	key := callPlanKey{architecture: spec.Architecture, kind: spec.Kind, abi: spec.ABI, count: len(sig.Params), floats: signatureFloats(sig)}
	cacheable := key.count <= 16 && len(sig.Results) == 1 && (sig.Results[0].Bits == 64 || sig.Results[0].Kind == abi.WordFloat) &&
		(sig.Results[0].Kind == abi.WordUnsigned || sig.Results[0].Kind == abi.WordFloat)
	for i, w := range sig.Params {
		switch {
		case w.Kind != abi.WordUnsigned && w.Kind != abi.WordFloat:
			cacheable = false
		case spec.Architecture == "386" && w.Bits == 64:
			key.wide |= 1 << min(i, 15)
		case spec.Architecture == "386" && w.Bits == 32:
		case w.Bits != 64:
			cacheable = false
		}
	}
	if cacheable {
		callPlans.RLock()
		effect, ok := callPlans.values[key]
		callPlans.RUnlock()
		if ok {
			return effect, nil
		}
	}
	effect, err := PreflightCall(spec)
	if err == nil && cacheable {
		clip := func(s []string) []string { return s[:len(s):len(s)] }
		effect.ArgumentRegisters = clip(effect.ArgumentRegisters)
		effect.ClobberedRegisters = clip(effect.ClobberedRegisters)
		effect.ClobberedFPRegisters = clip(effect.ClobberedFPRegisters)
		effect.ClobberedSpecialRegisters = clip(effect.ClobberedSpecialRegisters)
		effect.ArgumentLocations = effect.ArgumentLocations[:len(effect.ArgumentLocations):len(effect.ArgumentLocations)]
		for i := range effect.ArgumentLocations {
			w := effect.ArgumentLocations[i].Words
			effect.ArgumentLocations[i].Words = w[:len(w):len(w)]
		}
		effect.ResultRegisters = clip(effect.ResultRegisters)
		effect.ResultLocations = effect.ResultLocations[:len(effect.ResultLocations):len(effect.ResultLocations)]
		for i := range effect.ResultLocations {
			w := effect.ResultLocations[i].Words
			effect.ResultLocations[i].Words = w[:len(w):len(w)]
		}
		callPlans.Lock()
		if len(callPlans.values) < 512 {
			callPlans.values[key] = effect
		}
		callPlans.Unlock()
	}
	return effect, err
}

// cachedCall is cachedCallEffect(callSpec(...)) that builds the spec only
// on a cache miss. Its key is the one cachedCallEffect derives from that
// spec.
func cachedCall(architecture string, kind abi.CallKind, flavor abi.Flavor, count int, words []int, floats floatPassing) (abi.CallEffect, error) {
	if count < 62 {
		floats &^= floatArgumentMask &^ (1<<count - 1)
	}
	key := callPlanKey{architecture: architecture, kind: kind, abi: flavor, count: count, floats: floats}
	cacheable := count <= 16
	if architecture == "386" && words != nil {
		for i, w := range words[:min(count, len(words))] {
			switch w {
			case 1:
			case 2:
				key.wide |= 1 << min(i, 15)
			default:
				cacheable = false
			}
		}
	}
	if cacheable {
		callPlans.RLock()
		effect, ok := callPlans.values[key]
		callPlans.RUnlock()
		if ok {
			return effect, nil
		}
	}
	return cachedCallEffect(callSpec(architecture, kind, flavor, count, words, floats))
}
