package jsonx

import (
	"bytes"
	"encoding/json"
	"io"
)

// Marshal keeps all JSON encoding inside this small wrapper so callers do not
// accidentally mix formatting/compacting rules across the configurator.
func Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func MarshalIndent(v any, prefix, indent string) ([]byte, error) {
	return json.MarshalIndent(v, prefix, indent)
}

func Unmarshal(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(v)
}

func UnmarshalJsonStr(data string, v any) error {
	return Unmarshal([]byte(data), v)
}

func Decode(reader io.Reader, v any) error {
	dec := json.NewDecoder(reader)
	dec.UseNumber()
	return dec.Decode(v)
}

func GetJsonType(data json.RawMessage) string {
	if len(data) == 0 {
		return ""
	}
	var v any
	if err := Unmarshal(data, &v); err != nil {
		return ""
	}
	switch v.(type) {
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case json.Number:
		return "number"
	case bool:
		return "boolean"
	default:
		return ""
	}
}
