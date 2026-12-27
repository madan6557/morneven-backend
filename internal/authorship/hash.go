package authorship

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"
)

// Canonicalize converts arbitrary JSON-like values into a deterministic structure
// matching src/modules/content-authorship/service.ts:
//   - time.Time formatted as JS Date.toISOString() (2006-01-02T15:04:05.000Z)
//   - map keys sorted lexicographically by UTF-16/ASCII code point
//   - slices recursively canonicalized
func Canonicalize(v any) any {
	switch val := v.(type) {
	case time.Time:
		return val.UTC().Format("2006-01-02T15:04:05.000Z")
	case *time.Time:
		if val == nil {
			return nil
		}
		return val.UTC().Format("2006-01-02T15:04:05.000Z")
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = Canonicalize(item)
		}
		return out
	case []map[string]any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = Canonicalize(item)
		}
		return out
	case map[string]any:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return orderedMap{keys: keys, data: val}
	default:
		return v
	}
}

type orderedMap struct {
	keys []string
	data map[string]any
}

func (om orderedMap) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range om.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, err := marshalNoEscape(k)
		if err != nil {
			return nil, err
		}
		vb, err := marshalNoEscape(Canonicalize(om.data[k]))
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(vb)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	// Strip trailing newline added by json.Encoder.Encode.
	b := buf.Bytes()
	if len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	return b, nil
}

// RevisionHash computes the exact SHA-256 hex digest matching Node's revisionOf().
func RevisionHash(v any) (string, error) {
	raw, err := marshalNoEscape(Canonicalize(v))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
