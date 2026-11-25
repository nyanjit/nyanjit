package compile

import (
	"github.com/moriyoshi/nyanjit/backend/machine"
)

// No control buffer escapes into the final physical program.
type controlBuffers struct {
	history                      struct{ fragments, fragmentMeasures, exportSlots, exportHomes, results, positions, incoming, resultRegisters, resultWords, resultWordCounts, flagReports, edgePlans, bound, labels, steps, blockOf, entries, labelClasses machine.BufferHistory }
	fragments                    [][]locatedInsn
	fragmentMeasures             [][]fragmentMeasure
	exportSlots                  []map[int]int
	exportHomes                  []map[int]exportLocation
	results, positions, incoming []int
	resultRegisters              []physReg
	resultWords                  [][2]physReg
	resultWordCounts             []uint8
	flagReports                  []flagState
	edgePlans                    []plannedEdge
	bound, labels                []bool
	steps                        []emissionStep
	blockOf                      []int
	entries                      []blockEntry
	labelClasses                 []int32 // see labelClasses
	// A pass's segment ops and segments, its fragment bodies, which the
	// fragment emitters build in place, their measures and the fragment
	// emitters. They live until the pass ends; the arenas keep their last
	// chunk.
	arenas struct {
		history   struct{ ops, segments, fragments, measures, emitters machine.BufferHistory }
		ops       []instruction
		segments  []builderSegment
		fragments []locatedInsn
		measures  []fragmentMeasure
		emitters  []physicalEmitter
	}
	// template is the emitter a pass copies its fragment emitters from.
	template physicalEmitter
	// The export maps a pass takes, kept for the next pass, the number it
	// took and the most entries one held.
	maps struct {
		homes                []map[int]exportLocation
		slots                []map[int]int
		homesUsed, slotsUsed int
		peak                 int
	}
}

// takeMap returns an empty map from pool, which keeps the maps a pass takes
// for the next pass; used counts the pass's maps.
func takeMap[K comparable, V any](pool *[]map[K]V, used *int, hint int) map[K]V {
	if *used < len(*pool) {
		m := (*pool)[*used]
		*used++
		clear(m)
		return m
	}
	m := make(map[K]V, hint)
	*pool = append(*pool, m)
	*used++
	return m
}

func (b *controlBuffers) mapBytes() int {
	return len(b.maps.homes)*retainedMapBytes[int, exportLocation](b.maps.peak) + len(b.maps.slots)*retainedMapBytes[int, int](b.maps.peak)
}

// retained reports the retained bytes and whether a buffer exceeds its
// limit: arenaLimit for the fragment and body arenas, scratchBufferLimit
// for the others.
func (b *controlBuffers) retained(arenaLimit int) (int, bool) {
	total := b.mapBytes()
	big := false
	for _, n := range []int{bufferBytes(b.fragments), bufferBytes(b.fragmentMeasures), bufferBytes(b.exportSlots), bufferBytes(b.exportHomes), bufferBytes(b.results), bufferBytes(b.positions), bufferBytes(b.incoming), bufferBytes(b.resultRegisters), bufferBytes(b.resultWords), bufferBytes(b.resultWordCounts), bufferBytes(b.flagReports), bufferBytes(b.edgePlans), bufferBytes(b.bound), bufferBytes(b.labels), bufferBytes(b.steps), bufferBytes(b.blockOf), bufferBytes(b.entries), bufferBytes(b.labelClasses), bufferBytes(b.arenas.ops), bufferBytes(b.arenas.segments), bufferBytes(b.arenas.emitters)} {
		total += n
		big = big || n > scratchBufferLimit
	}
	for _, n := range []int{bufferBytes(b.arenas.fragments), bufferBytes(b.arenas.measures)} {
		total += n
		big = big || n > arenaLimit
	}
	return total, big
}

// arenasLarge reports whether the fragment or body arena exceeds
// scratchBufferLimit, the demand recurring large lowerings keep.
func (b *controlBuffers) arenasLarge() bool {
	return bufferBytes(b.arenas.fragments) > scratchBufferLimit || bufferBytes(b.arenas.measures) > scratchBufferLimit
}
func (b *controlBuffers) release(poison bool) {
	// A set-up emitter has a size function; most compiles never set one.
	if b.template.size != nil {
		b.template = physicalEmitter{}
	}
	if poison {
		for _, buf := range b.fragments[:cap(b.fragments)] {
			for i := range buf[:cap(buf)] {
				buf[:cap(buf)][i] = locatedInsn{ins: physicalInsn{Op: 255}, pc: -0x5a5a}
			}
		}
		for _, m := range b.exportSlots[:cap(b.exportSlots)] {
			clear(m)
		}
		for _, m := range b.exportHomes[:cap(b.exportHomes)] {
			clear(m)
		}
		for i := range b.entries[:cap(b.entries)] {
			entry := &b.entries[:cap(b.entries)][i]
			for _, row := range [][]int{entry.registers, entry.slots} {
				for k := range row[:cap(row)] {
					row[:cap(row)][k] = -0x5a5a
				}
			}
			for k := range entry.words[:cap(entry.words)] {
				entry.words[:cap(entry.words)][k] = 255
			}
			entry.compactPin = -0x5a5a
		}
		for i := range b.labelClasses[:cap(b.labelClasses)] {
			b.labelClasses[:cap(b.labelClasses)][i] = -0x5a5a
		}
		for i := range b.resultRegisters[:cap(b.resultRegisters)] {
			b.resultRegisters[:cap(b.resultRegisters)][i] = 255
		}
		for i := range b.resultWords[:cap(b.resultWords)] {
			b.resultWords[:cap(b.resultWords)][i] = [2]physReg{255, 255}
		}
		for _, buf := range [][]bool{b.bound, b.labels} {
			for i := range buf[:cap(buf)] {
				buf[:cap(buf)][i] = true
			}
		}
	}
	a := &b.arenas
	if poison {
		for i := range a.fragments[:cap(a.fragments)] {
			a.fragments[:cap(a.fragments)][i] = locatedInsn{ins: physicalInsn{Op: 255}, pc: -0x5a5a}
		}
		for i := range a.measures[:cap(a.measures)] {
			a.measures[:cap(a.measures)][i] = unmeasuredFragment
		}
		for i := range a.ops[:cap(a.ops)] {
			a.ops[:cap(a.ops)][i] = instruction{Op: 255, A: -0x5a5a, B: -0x5a5a, C: -0x5a5a}
		}
	} else {
		clear(a.fragments[:cap(a.fragments)])
		clear(a.measures[:cap(a.measures)])
		clear(a.ops[:cap(a.ops)])
	}
	clear(a.segments[:cap(a.segments)])
	clear(a.emitters[:cap(a.emitters)])
	a.ops, a.segments, a.fragments, a.emitters = a.ops[:0], a.segments[:0], a.fragments[:0], a.emitters[:0]
	a.measures = a.measures[:0]
	clear(b.fragments[:cap(b.fragments)])
	clear(b.fragmentMeasures[:cap(b.fragmentMeasures)])
	clear(b.exportSlots[:cap(b.exportSlots)])
	clear(b.exportHomes[:cap(b.exportHomes)])
	clear(b.steps[:cap(b.steps)])
	clear(b.entries[:cap(b.entries)])
	clear(b.edgePlans[:cap(b.edgePlans)])
	b.fragments = b.fragments[:0]
	b.fragmentMeasures = b.fragmentMeasures[:0]
	b.exportSlots = b.exportSlots[:0]
	b.exportHomes = b.exportHomes[:0]
	b.steps = b.steps[:0]
	b.blockOf = b.blockOf[:0]
	b.entries = b.entries[:0]
	b.edgePlans = b.edgePlans[:0]
	if poison {
		for _, v := range [][]int{b.results, b.positions, b.incoming, b.blockOf} {
			v = v[:cap(v)]
			for i := range v {
				v[i] = -0x5a5a
			}
		}
		for i := range b.flagReports[:cap(b.flagReports)] {
			b.flagReports[:cap(b.flagReports)][i] = flagState{Modified: 255}
		}
		for i := range b.resultWordCounts[:cap(b.resultWordCounts)] {
			b.resultWordCounts[:cap(b.resultWordCounts)][i] = 255
		}
	}
}

// decay drops buffers over their limit (arenaLimit for the fragment and
// measure arenas, see retained) or with excess capacity for their recent demand.
func (b *controlBuffers) decay(arenaLimit int) {
	b.maps.homes, b.maps.slots, b.maps.peak = nil, nil, 0
	decayBuffer(&b.fragments, &b.history.fragments)
	decayBuffer(&b.fragmentMeasures, &b.history.fragmentMeasures)
	decayBuffer(&b.exportSlots, &b.history.exportSlots)
	decayBuffer(&b.exportHomes, &b.history.exportHomes)
	decayBuffer(&b.results, &b.history.results)
	decayBuffer(&b.positions, &b.history.positions)
	decayBuffer(&b.incoming, &b.history.incoming)
	decayBuffer(&b.resultRegisters, &b.history.resultRegisters)
	decayBuffer(&b.resultWords, &b.history.resultWords)
	decayBuffer(&b.resultWordCounts, &b.history.resultWordCounts)
	decayBuffer(&b.flagReports, &b.history.flagReports)
	decayBuffer(&b.edgePlans, &b.history.edgePlans)
	decayBuffer(&b.bound, &b.history.bound)
	decayBuffer(&b.labels, &b.history.labels)
	decayBuffer(&b.steps, &b.history.steps)
	decayBuffer(&b.blockOf, &b.history.blockOf)
	decayBuffer(&b.entries, &b.history.entries)
	decayBuffer(&b.labelClasses, &b.history.labelClasses)
	decayBuffer(&b.arenas.ops, &b.arenas.history.ops)
	decayBuffer(&b.arenas.segments, &b.arenas.history.segments)
	decayBufferWithin(&b.arenas.fragments, &b.arenas.history.fragments, arenaLimit)
	decayBufferWithin(&b.arenas.measures, &b.arenas.history.measures, arenaLimit)
	decayBuffer(&b.arenas.emitters, &b.arenas.history.emitters)
}
