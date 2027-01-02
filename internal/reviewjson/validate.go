// Package reviewjson checks reviewed plan objects before typed decoding.
package reviewjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf8"
)

const MaxDepth = 64

func Validate(data []byte, validKey func(string) bool, checkObject func(map[string]struct{}) error) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("reviewed plan is not valid UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := rejectDuplicateKeys(dec, 0, validKey, checkObject); err != nil {
		return fmt.Errorf("reviewed plan JSON: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return fmt.Errorf("reviewed plan JSON contains trailing data")
		}
		return fmt.Errorf("reviewed plan JSON trailing data: %w", err)
	}
	return nil
}

// rejectDuplicateKeys walks the complete JSON token stream. encoding/json's
// ordinary struct decoder accepts duplicate keys (last value wins), so this
// check must precede parsing into the authoritative plan type. Keys are
// compared after JSON escape decoding, including within nested objects.
func rejectDuplicateKeys(dec *json.Decoder, depth int, validKey func(string) bool, checkObject func(map[string]struct{}) error) error {
	if depth > MaxDepth {
		return fmt.Errorf("JSON nesting exceeds %d levels", MaxDepth)
	}
	token, err := dec.Token()
	if err != nil {
		return err
	}
	// No v2 value is nullable. Decoding null into a bool silently retains false.
	if token == nil {
		return fmt.Errorf("null value in reviewed plan")
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for dec.More() {
			t, err := dec.Token()
			if err != nil {
				return err
			}
			key, ok := t.(string)
			if !ok {
				return fmt.Errorf("invalid object key")
			}
			if !validKey(key) {
				return fmt.Errorf("noncanonical reviewed plan key")
			}
			if _, exists := seen[key]; exists {
				return fmt.Errorf("duplicate JSON object key")
			}
			seen[key] = struct{}{}
			if err := rejectDuplicateKeys(dec, depth+1, validKey, checkObject); err != nil {
				return err
			}
		}
		end, err := dec.Token()
		if err != nil {
			return err
		}
		if checkObject != nil {
			if err := checkObject(seen); err != nil {
				return err
			}
		}
		if end != json.Delim('}') {
			return fmt.Errorf("invalid object terminator")
		}
	case '[':
		for dec.More() {
			if err := rejectDuplicateKeys(dec, depth+1, validKey, checkObject); err != nil {
				return err
			}
		}
		end, err := dec.Token()
		if err != nil {
			return err
		}
		if end != json.Delim(']') {
			return fmt.Errorf("invalid array terminator")
		}
	default:
		return fmt.Errorf("unexpected JSON delimiter %q", delim)
	}
	return nil
}
