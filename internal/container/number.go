package container

import (
	"encoding/json/jsontext"
	"fmt"
	"strconv"
)

// Number prints the way JSON writes it. A float64 turns into "1.234567e+06" at seven
// digits.
type Number float64

func (n Number) String() string { return jsontext.Float(float64(n)).String() }

// Integer is an integer a float64 would change. It prints every digit, and takes
// the string and float verbs that a Number does.
type Integer int64

func (n Integer) Format(s fmt.State, verb rune) {
	switch verb {
	case 'e', 'E', 'f', 'F', 'g', 'G':
		fmt.Fprintf(s, fmt.FormatString(s, verb), float64(n))
	case 's', 'q':
		fmt.Fprintf(s, fmt.FormatString(s, verb), strconv.FormatInt(int64(n), 10))
	default:
		fmt.Fprintf(s, fmt.FormatString(s, verb), int64(n))
	}
}

// ReadableNumbers copies v, a Fields or what its Map returns, with every float64 as a Number
// and every int64 as an Integer.
func ReadableNumbers(v any) any {
	switch v := v.(type) {
	case Fields[any]:
		return ReadableNumbers(v.Map())
	case float64:
		return Number(v)
	case int64:
		return Integer(v)
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = ReadableNumbers(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = ReadableNumbers(item)
		}
		return out
	}
	return v
}
