//go:build !nyanjit_crypto

package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

type cryptoFeatures struct{}

func (l *vectorLegalizer) streamCrypto(*baselineEngine) {}

func (l *vectorLegalizer) enableCrypto(compileOptions) {}

func (l *vectorLegalizer) startSegment() {}

func nativeCRC(abi.ResolvedCPU) bool { return false }

func (l *vectorLegalizer) cryptoOperation(int, ir.Instruction) error {
	return unsupportedf("crypto intrinsic requires -tags nyanjit_crypto")
}

func (e *baselineEngine) lowerCrypto(*bRec, int8, [3]int8) {}
