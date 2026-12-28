package configjson

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type entry struct {
	Layer string `json:"layer"`
}

type document struct {
	Version int              `json:"version"`
	Entries []entry          `json:"entries"`
	Named   map[string]entry `json:"named"`
}

func TestDecodeKeepsWhatTheDocumentOmits(t *testing.T) {
	target := document{Version: 7, Entries: []entry{{Layer: "domain"}}}
	require.NoError(t, Decode([]byte(`{"Version": 1}`), &target))
	assert.Equal(t, document{Version: 1, Entries: []entry{{Layer: "domain"}}}, target)
}

func TestDecodeNamesTheRejectedKey(t *testing.T) {
	tests := []struct {
		name     string
		contents string
		key      string
		unknown  bool
	}{
		{"unknown", `{"versoin": 1}`, "versoin", true},
		{"unknown in an array", `{"entries": [{}, {"layre": "a"}]}`, "entries[1].layre", true},
		{"unknown below a numeric key", `{"named": {"1": {"layre": "a"}}}`, "named.1.layre", true},
		{"unknown key holding a slash", `{"a/b~c": 1}`, "a/b~c", true},
		{"unknown before malformed content", `{"entries": [{"layre": "a"`, "entries[0].layre", true},
		{"repeated", `{"version": 1, "version": 1}`, "version", false},
		{"repeated in another case", `{"version": 1, "VERSION": 2}`, "VERSION", false},
		{"repeated in an array", `{"entries": [{"layer": "a", "layer": "b"}]}`, "entries[0].layer", false},
		{"repeated map key", `{"named": {"a": {}, "a": {}}}`, "named.a", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var target document
			err := Decode([]byte(test.contents), &target)
			keyError := &KeyError{}
			require.ErrorAs(t, err, &keyError)
			assert.Equal(t, test.key, keyError.Key)
			assert.Equal(t, test.unknown, keyError.Unknown)
			key, unknown := UnknownKey(err)
			assert.Equal(t, test.unknown, unknown)
			if unknown {
				assert.Equal(t, test.key, key)
			}
		})
	}
}

func TestDecodeRequiresExactlyOneValue(t *testing.T) {
	for _, contents := range []string{``, `{`, `{"version": 1} {}`, `{"version": 1}}`, `{"version": 1}]`, `{"version": 1},`, `{"version": 1} null`} {
		var target document
		require.Error(t, Decode([]byte(contents), &target), contents)
	}
}

func TestDecodeOptionsOverrideTheDefaults(t *testing.T) {
	var target document
	require.NoError(t, Decode([]byte(`{"other": 1}`), &target, json.RejectUnknownMembers(false)))
	_, unknown := UnknownKey(Decode([]byte(`{"Version": 1}`), &target, json.MatchCaseInsensitiveNames(false)))
	assert.True(t, unknown)
}

func TestRejectNull(t *testing.T) {
	require.NoError(t, RejectNull([]byte(`{"version": 1, "entries": ["null"]}`)))
	require.NoError(t, RejectNull([]byte(`{"version": `)))
	require.EqualError(t, RejectNull([]byte(`null`)), "the document must not be null")
	require.EqualError(t, RejectNull([]byte(`{"named": {"a": {"layer": null}}}`)), `key "named.a.layer" must not be null`)
	require.EqualError(t, RejectNull([]byte(`{"entries": [{}, null]}`)), `key "entries[1]" must not be null`)
}
