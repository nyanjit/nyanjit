//go:build !nyanjit_crypto

package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

type cryptoFeatures struct{}

func (l *vectorLegalizer) streamCrypto(*baselineEngine) {}

func (l *vectorLegalizer) enableCrypto(compileOptions) {}

func nativeCRC(abi.ResolvedCPU) bool { return false }

func (l *vectorLegalizer) cryptoOperation(int, ir.Instruction) error { return ErrUnsupported }

func (e *baselineEngine) lowerCrypto(*bRec, int8, [3]int8) {}

func isCRC(*ir.Instruction) bool { return false }

func hasCRC(*ir.Program) bool { return false }
