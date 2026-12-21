//go:build nyanjit_generate_stream_fields

package compile

// External IR tests import compile. Let go generate ./ir build their test
// binary without a generated file. The generator runs neither Stream
// validation nor instruction selection.
var checkFieldRules *[256]checkFields
