//go:build !nyanjit_crypto

package irinterp

import "github.com/nyanjit/nyanjit/ir"

func (*machine) crypto(int, *ir.Instruction) bool { return false }
