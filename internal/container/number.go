package container

import "encoding/json/jsontext"

// Number prints the way JSON writes it. A float64 turns into "1.234567e+06" at seven
// digits.
type Number float64

func (n Number) String() string { return jsontext.Float(float64(n)).String() }

// ReadableNumbers copies v, as Fields.Map returns it, with every float64 as a Number.
func ReadableNumbers(v any) any {
	switch v := v.(type) {
	case float64:
		return Number(v)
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
