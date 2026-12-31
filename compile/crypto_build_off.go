//go:build !nyanjit_crypto

package compile

// CryptoLowering reports whether this build lowers the crypto functions of
// backend/intrinsic to machine code: true when built with -tags
// nyanjit_crypto. Without the tag, lowering a crypto call fails with an
// error that matches ErrUnsupported.
const CryptoLowering = false
