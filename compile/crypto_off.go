//go:build !nyanjit_crypto

package compile

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

type cryptoFeatures struct{}

func (l *vectorLegalizer) streamCrypto(*baselineEngine) {}

func (l *vectorLegalizer) enableCrypto(compileOptions) {}

func nativeCRC(abi.ResolvedCPU) bool { return false }

func (l *vectorLegalizer) cryptoOperation(int, ir.Instruction) error {
	return fmt.Errorf("crypto intrinsic requires -tags nyanjit_crypto: %w", ErrUnsupported)
}

func (e *baselineEngine) lowerCrypto(*bRec, int8, [3]int8) {}
