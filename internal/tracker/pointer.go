package tracker

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

var pointerUnescaper = strings.NewReplacer("~1", "/", "~0", "~")

func validPointer(pointer string) bool {
	if !strings.HasPrefix(pointer, "/") {
		return false
	}
	for index := range len(pointer) {
		if pointer[index] != '~' {
			continue
		}
		if index+1 == len(pointer) || pointer[index+1] != '0' && pointer[index+1] != '1' {
			return false
		}
	}
	return true
}

// textAt reads the string or number an RFC 6901 JSON Pointer names, or "".
func textAt(document []byte, pointer string) string {
	decoder := json.NewDecoder(bytes.NewReader(document))
	decoder.UseNumber()
	var current any
	if decoder.Decode(&current) != nil || !validPointer(pointer) {
		return ""
	}
	for token := range strings.SplitSeq(pointer[1:], "/") {
		token = pointerUnescaper.Replace(token)
		switch container := current.(type) {
		case map[string]any:
			current = container[token]
		case []any:
			index, err := strconv.Atoi(token)
			if err != nil || index < 0 || index >= len(container) {
				return ""
			}
			current = container[index]
		default:
			return ""
		}
	}
	switch value := current.(type) {
	case string:
		return strings.TrimSpace(value)
	case json.Number:
		return value.String()
	default:
		return ""
	}
}
