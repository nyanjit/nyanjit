package builder

import "github.com/nyanjit/nyanjit/ir"

// A byte slice in a sealed instruction must not keep the temporary compact
// instruction metadata alive. Allocate the two independently, in batches.
type vectorPayloads struct {
	bytes  []byte
	extras []instructionExtra
}

func (b *Builder) vectorBytes(n int) []byte {
	if b.seg != nil || b.storageOwner != b || b.control != nil {
		return make([]byte, n)
	}
	p := b.payloads
	if p == nil {
		// Do not start a chunk for an isolated vector.
		if b.codeSize == 0 {
			return make([]byte, n)
		}
		prev := b.values[b.codeSize-1].op
		if prev != ir.OpVConst && prev != ir.OpVShuffle {
			return make([]byte, n)
		}
		p = new(vectorPayloads)
		b.payloads = p
	}
	if len(p.bytes) < n {
		p.bytes = make([]byte, 256)
	}
	v := p.bytes[:n:n]
	p.bytes = p.bytes[n:]
	return v
}

// Vector payloads are exact-sized and already owned. Attach them after
// append so they need no compaction pass. Streams and scope captures keep
// the usual append path, which may consume the instruction synchronously.
func (b *Builder) appendVectorData(i instruction, data []byte) Value {
	if b.seg != nil || b.storageOwner != b || b.control != nil {
		i.Data = data
		return b.append(i)
	}
	v := b.append(i)
	if v.id < len(b.code) {
		b.code[v.id].Data = data
		return v
	}
	p := b.payloads
	if p == nil {
		b.storedAt(v.id).extra = &instructionExtra{Data: data}
		return v
	}
	if len(p.extras) == 0 {
		p.extras = make([]instructionExtra, 32)
	}
	e := &p.extras[0]
	p.extras = p.extras[1:]
	e.Data = data
	b.storedAt(v.id).extra = e
	return v
}
