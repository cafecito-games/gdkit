// Package configjson is the strict JSON decoder shared by every gdkit
// configuration file.
//
// A configuration that is not enforced as written is worse than one that fails
// to load, so the decoder refuses what encoding/json accepts silently: content
// after the document, a key written twice, and a key the schema does not
// define. Every such error names the offending key's full path.
package configjson

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// KeyError is a configuration key that cannot be accepted.
type KeyError struct {
	// Key is the key's path from the document root, as in
	// "classifications[0].layer".
	Key string
	// Unknown is whether the schema does not define the key, as opposed to
	// the key being repeated or null.
	Unknown bool

	message string
}

func (e *KeyError) Error() string { return e.message }

// UnknownKey returns the path of the key err rejects as undefined, if that is
// what err reports.
func UnknownKey(err error) (string, bool) {
	keyError, ok := errors.AsType[*KeyError](err)
	if !ok || !keyError.Unknown {
		return "", false
	}
	return keyError.Key, true
}

// Decode decodes data, which must be exactly one JSON value, onto target. A
// field the document omits keeps the value target already holds.
//
// Keys match fields without regard to case, as encoding/json has always
// matched them, and two spellings of one field count as a repeated key.
// Options override those defaults.
func Decode(data []byte, target any, options ...json.Options) error {
	settings := []json.Options{
		jsonv1.DefaultOptionsV1(),
		// The legacy error types do not carry the key's location.
		jsonv1.ReportErrorsWithLegacySemantics(false),
		jsontext.AllowDuplicateNames(false),
		json.RejectUnknownMembers(true),
	}
	err := json.Unmarshal(data, target, append(settings, options...)...)
	if err == nil {
		return nil
	}
	if semantic, ok := errors.AsType[*json.SemanticError](err); ok && errors.Is(err, json.ErrUnknownName) {
		key := keyPath(data, semantic.JSONPointer)
		return &KeyError{Key: key, Unknown: true, message: fmt.Sprintf("unknown key %q", key)}
	}
	if syntactic, ok := errors.AsType[*jsontext.SyntacticError](err); ok && errors.Is(err, jsontext.ErrDuplicateName) {
		key := keyPath(data, syntactic.JSONPointer)
		return &KeyError{Key: key, message: fmt.Sprintf("key %q appears more than once", key)}
	}
	return err
}

// RejectNull reports the first null in data. A null decodes as though its key
// were absent, so a schema with no nullable field can use this to keep a
// setting from being dropped silently. Malformed data is left for Decode.
func RejectNull(data []byte) error {
	decoder := jsontext.NewDecoder(bytes.NewReader(data), jsontext.AllowDuplicateNames(true))
	for {
		token, err := decoder.ReadToken()
		if err != nil {
			return nil
		}
		if token.Kind() != jsontext.KindNull {
			continue
		}
		key := keyPath(data, decoder.StackPointer())
		if key == "" {
			return &KeyError{message: "the document must not be null"}
		}
		return &KeyError{Key: key, message: fmt.Sprintf("key %q must not be null", key)}
	}
}

// keyPath renders a JSON pointer in the dotted form gdkit reports. A pointer
// spells an array index and a numeric object key alike, so the containers in
// the document decide which one each token is.
func keyPath(data []byte, pointer jsontext.Pointer) string {
	var path strings.Builder
	current := jsontext.Value(data)
	for token := range pointer.Tokens() {
		if current.Kind() == jsontext.KindBeginArray {
			fmt.Fprintf(&path, "[%s]", token)
		} else {
			if path.Len() > 0 {
				path.WriteByte('.')
			}
			path.WriteString(token)
		}
		current = child(current, token)
	}
	return path.String()
}

// child returns the element or member of container that token names, or nil.
// It reads only as far as that value, because the document may be malformed
// after it.
func child(container jsontext.Value, token string) jsontext.Value {
	decoder := jsontext.NewDecoder(bytes.NewReader(container), jsontext.AllowDuplicateNames(true))
	opening, err := decoder.ReadToken()
	if err != nil {
		return nil
	}
	isArray := opening.Kind() == jsontext.KindBeginArray
	for index := 0; ; index++ {
		name := strconv.Itoa(index)
		if !isArray {
			member, err := decoder.ReadToken()
			if err != nil || member.Kind() != jsontext.KindString {
				return nil
			}
			name = member.String()
		}
		if name == token {
			// The rest of the container is handed on unparsed, so a value
			// that never closes still reports the kind it opened with.
			return remaining(container, decoder)
		}
		if err := decoder.SkipValue(); err != nil {
			return nil
		}
	}
}

// remaining returns the unread part of container, past any separator.
func remaining(container jsontext.Value, decoder *jsontext.Decoder) jsontext.Value {
	return bytes.TrimLeft(container[decoder.InputOffset():], " \t\r\n:,")
}
