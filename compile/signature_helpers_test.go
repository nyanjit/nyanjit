package compile

import "github.com/moriyoshi/nyanjit/builder"

// oneValue returns the single result Value of a call.
func oneValue(values []builder.Value, err error) (builder.Value, error) {
	if err != nil || len(values) == 0 {
		return builder.Value{}, err
	}
	return values[0], nil
}
