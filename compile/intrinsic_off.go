//go:build !nyanjit_crypto

package compile

import "github.com/nyanjit/nyanjit/backend/machine"

const machineIntrinsic = machine.OpCallSymbol + 1
