package abi

import "slices"

// Clone returns an independent resource/effect report snapshot.
// Nil and non-nil empty slices retain their shape, including nested locations.
func (report EmissionReport) Clone() EmissionReport {
	report.Signature = report.Signature.Clone()
	stringFields := []*[]string{&report.CPU.Extensions, &report.ArgumentRegisters, &report.ResultRegisters, &report.ClobberedRegisters, &report.ClobberedFPRegisters, &report.ClobberedSpecialRegisters}
	strings := 0
	for _, field := range stringFields {
		strings += len(*field)
	}
	words := 0
	for _, location := range report.ArgumentLocations {
		words += len(location.Words)
	}
	for _, location := range report.ResultLocations {
		words += len(location.Words)
	}
	locations := len(report.ArgumentLocations) + len(report.ResultLocations)
	// Empty payloads need no storage. Detach even empty slices from their
	// backing arrays, preserving shape without retaining caller capacity.
	if strings == 0 && words == 0 && locations == 0 && len(report.VectorOperations) == 0 {
		for _, field := range stringFields {
			if *field != nil {
				*field = []string{}
			}
		}
		if report.ArgumentLocations != nil {
			report.ArgumentLocations = []ValueLocation{}
		}
		if report.ResultLocations != nil {
			report.ResultLocations = []ValueLocation{}
		}
		if report.VectorOperations != nil {
			report.VectorOperations = []VectorOperation{}
		}
		return report
	}
	// Pack ordinary scalar reports in one typed allocation. Large reports use
	// the general slabs below; each slice is clipped to protect its siblings.
	if strings <= 8 && words <= 4 && locations <= 3 && len(report.VectorOperations) == 0 {
		storage := new(struct {
			strings   [8]string
			locations [3]ValueLocation
			words     [4]WordLocation
		})
		data := storage.strings[:]
		for _, field := range stringFields {
			if *field != nil {
				n := copy(data, *field)
				*field, data = data[:n:n], data[n:]
			}
		}
		dataLocations := storage.locations[:]
		dataWords := storage.words[:]
		for _, list := range []*[]ValueLocation{&report.ArgumentLocations, &report.ResultLocations} {
			if *list == nil {
				continue
			}
			n := copy(dataLocations, *list)
			*list, dataLocations = dataLocations[:n:n], dataLocations[n:]
			for i := range *list {
				location := &(*list)[i]
				if location.Words != nil {
					n := copy(dataWords, location.Words)
					location.Words, dataWords = dataWords[:n:n], dataWords[n:]
				}
			}
		}
		if report.VectorOperations != nil {
			report.VectorOperations = []VectorOperation{}
		}
		return report
	}
	packStrings(stringFields...)
	report.VectorOperations = slices.Clone(report.VectorOperations)
	report.ArgumentLocations, report.ResultLocations = cloneLocations(report.ArgumentLocations, report.ResultLocations)

	return report
}

// Clone makes a callee-effect snapshot independent of every variable-length
// register and ABI-location field, preserving nil versus non-nil empty slices.
func (effect CallEffect) Clone() CallEffect {
	effect.Signature = effect.Signature.Clone()
	packStrings(&effect.ArgumentRegisters, &effect.ResultRegisters, &effect.ClobberedRegisters, &effect.ClobberedFPRegisters, &effect.ClobberedSpecialRegisters)
	effect.ArgumentLocations, effect.ResultLocations = cloneLocations(effect.ArgumentLocations, effect.ResultLocations)

	return effect
}

// Clip every packed slice so appending cannot overwrite a sibling field.
func packStrings(fields ...*[]string) {
	count := 0
	for _, f := range fields {
		count += len(*f)
	}
	data := make([]string, count)
	for _, f := range fields {
		if *f == nil {
			continue
		}
		n := copy(data, *f)
		*f = data[:n:n]
		data = data[n:]
	}
}

// cloneLocations copies two location lists and their words into fresh
// storage, preserving nil versus empty shapes.
func cloneLocations(arguments, results []ValueLocation) ([]ValueLocation, []ValueLocation) {
	count := 0
	for _, list := range [2][]ValueLocation{arguments, results} {
		for _, location := range list {
			count += len(location.Words)
		}
	}
	words := make([]WordLocation, count)
	clone := func(list []ValueLocation) []ValueLocation {
		list = slices.Clone(list)
		for i := range list {
			if list[i].Words == nil {
				continue
			}
			n := copy(words, list[i].Words)
			list[i].Words = words[:n:n]
			words = words[n:]
		}
		return list
	}
	arguments = clone(arguments)
	return arguments, clone(results)
}
