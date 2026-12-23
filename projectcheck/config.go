package projectcheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/cafecito-games/gdkit/internal/buildinfo"
	"github.com/cafecito-games/gdkit/internal/failure"
	"github.com/cafecito-games/gdkit/internal/versiongate"
)

// DefaultConfigPath is where project check looks for its policy.
const DefaultConfigPath = ".gdkit/project.json"

// PresetPolicy is the policy for one export preset, keyed by its exact name.
type PresetPolicy struct {
	// DevelopmentGlobs classify files that should not ship in this preset.
	// They use Godot's filter syntax, so a glob that reports a file is also
	// the exclusion that removes it. A glob only classifies a file the preset
	// already selects; it cannot add one.
	DevelopmentGlobs []string `json:"development_globs,omitempty"`
	// MaxFileBytes and MaxTotalBytes are inclusive limits; a size equal to
	// its limit passes. An omitted limit is inactive.
	MaxFileBytes  *int64 `json:"max_file_bytes,omitempty"`
	MaxTotalBytes *int64 `json:"max_total_bytes,omitempty"`
}

// Config is the export audit policy.
type Config struct {
	Version int `json:"version"`
	// MinimumGdkitVersion is the floor this policy needs.
	MinimumGdkitVersion string `json:"minimum_gdkit_version,omitempty"`
	// RequiredPaths are literal project-relative files or directories that
	// must be present for the audit to mean anything. An addon manager's
	// lockfile does not prove its addons are installed, and an audit of a
	// tree they are missing from is clean for the wrong reason.
	RequiredPaths []string `json:"required_paths,omitempty"`
	// Severity overrides a rule's default severity.
	Severity map[string]Severity `json:"severity,omitempty"`
	// Presets holds per-preset policy. A name no preset has is an error, so
	// renaming a preset cannot silently retire its budget.
	Presets map[string]PresetPolicy `json:"presets,omitempty"`
}

// DefaultConfig is the policy applied when no file exists.
func DefaultConfig() Config {
	return Config{Version: 1}
}

// LoadConfig loads a policy. When name is empty it uses the default path and
// returns defaults if that file does not exist; an explicitly named file that
// is missing is an error.
func LoadConfig(root, name string) (Config, error) {
	implicit := name == ""
	if implicit {
		name = DefaultConfigPath
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(root, filepath.FromSlash(name))
	}
	data, err := os.ReadFile(name)
	if implicit && errors.Is(err, os.ErrNotExist) {
		return DefaultConfig(), nil
	}
	if err != nil {
		return Config{}, failure.WrapPath(failure.ConfigRead, name, fmt.Errorf("read project config: %w", err))
	}
	// The floor check below unmarshals the file, which requires it to be
	// exactly one JSON value; a decoder reads only the first value and never
	// looks at what follows.
	if !json.Valid(data) {
		return Config{}, failure.WrapPath(failure.ConfigParse, name,
			errors.New("parse project config: file must contain exactly one JSON value"))
	}
	// The floor is checked before anything else is rejected: a policy written
	// for a newer gdkit carries both the floor and the syntax that needed it,
	// so checking later would point the reader at a typo instead of at a
	// binary that is too old.
	if err := checkMinimumVersion(data, name); err != nil {
		return Config{}, failure.WrapKey(failure.ConfigVersionFloor, name, "minimum_gdkit_version", err)
	}
	if key, unknown, err := checkStrictDocument(data); err != nil {
		kind := failure.ConfigParse
		if unknown {
			kind = failure.ConfigUnknownKey
		}
		return Config{}, failure.WrapKey(kind, name, key, fmt.Errorf("parse project config: %w", err))
	}
	var config Config
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		if key, unknown := unknownField(err); unknown {
			return Config{}, failure.WrapKey(failure.ConfigUnknownKey, name, key,
				fmt.Errorf("parse project config: unknown key %q", key))
		}
		return Config{}, failure.WrapPath(failure.ConfigParse, name, fmt.Errorf("parse project config: %w", err))
	}
	if err := config.Validate(); err != nil {
		return Config{}, failure.WrapPath(failure.ConfigInvalid, name, err)
	}
	return config, nil
}

// unknownField recognizes encoding/json's unknown-field error, which has no
// type of its own.
func unknownField(err error) (string, bool) {
	rest, ok := strings.CutPrefix(err.Error(), "json: unknown field ")
	if !ok {
		return "", false
	}
	key, unquoteErr := strconv.Unquote(rest)
	if unquoteErr != nil {
		return rest, true
	}
	return key, true
}

// detectedVersion is the running binary's version, as a package variable so a
// test can load a policy as an arbitrary release would.
var detectedVersion = func() string { return buildinfo.Current().Version }

func checkMinimumVersion(data []byte, configPath string) error {
	var document struct {
		MinimumGdkitVersion string `json:"minimum_gdkit_version"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return nil
	}
	return versiongate.CheckFloor(configPath, document.MinimumGdkitVersion, detectedVersion())
}

// documentLevel is where in the policy document an object sits, which decides
// the keys it may hold.
type documentLevel int

const (
	levelRoot documentLevel = iota
	levelPresets
	levelPresetPolicy
	levelFree
)

// schemaKeys are the exact key spellings each fixed-shape object accepts.
var schemaKeys = map[documentLevel][]string{
	levelRoot:         {"version", "minimum_gdkit_version", "required_paths", "severity", "presets"},
	levelPresetPolicy: {"development_globs", "max_file_bytes", "max_total_bytes"},
}

// checkStrictDocument rejects what encoding/json accepts silently and a policy
// must not contain: an object key written twice, where the decoder keeps the
// last; a null, which decodes as though the key were absent; and a key in any
// spelling but the schema's, because the decoder matches field names without
// regard to case, so "MAX_FILE_BYTES" beside "max_file_bytes" would be two
// distinct keys to a duplicate check and one field to the decoder. In each
// case the policy enforced would not be the policy written. It returns the
// JSON path of the offending key.
func checkStrictDocument(data []byte) (string, bool, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return strictValue(decoder, "", levelRoot)
}

// strictValue reports the offending location, whether the offense is an
// unknown key, and the error.
func strictValue(decoder *json.Decoder, location string, level documentLevel) (string, bool, error) {
	token, err := decoder.Token()
	if err != nil {
		return location, false, err
	}
	switch token {
	case nil:
		return location, false, fmt.Errorf("%s must not be null", describeLocation(location))
	case json.Delim('{'):
		seen := map[string]struct{}{}
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return location, false, err
			}
			key, _ := keyToken.(string)
			child := key
			if location != "" {
				child = location + "." + key
			}
			if _, duplicate := seen[key]; duplicate {
				return child, false, fmt.Errorf("key %q appears more than once", child)
			}
			seen[key] = struct{}{}
			next := levelFree
			if allowed, fixed := schemaKeys[level]; fixed {
				if !contains(allowed, key) {
					return child, true, fmt.Errorf("unknown key %q", child)
				}
				if level == levelRoot && key == "presets" {
					next = levelPresets
				}
			} else if level == levelPresets {
				next = levelPresetPolicy
			}
			if failed, unknown, err := strictValue(decoder, child, next); err != nil {
				return failed, unknown, err
			}
		}
		_, err = decoder.Token()
		return location, false, err
	case json.Delim('['):
		for index := 0; decoder.More(); index++ {
			if failed, unknown, err := strictValue(decoder, fmt.Sprintf("%s[%d]", location, index), levelFree); err != nil {
				return failed, unknown, err
			}
		}
		_, err = decoder.Token()
		return location, false, err
	}
	return location, false, nil
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func describeLocation(location string) string {
	if location == "" {
		return "the document"
	}
	return fmt.Sprintf("key %q", location)
}

// compiledConfig holds everything validate compiles once.
type compiledConfig struct {
	severity map[string]Severity
	required []string
	presets  map[string]compiledPreset
}

type compiledPreset struct {
	// developmentGlobs keeps each glob's original spelling beside its compiled
	// form, so a suggestion can repeat what the policy says.
	developmentGlobs []string
	development      filters
	maxFileBytes     *int64
	maxTotalBytes    *int64
}

// Validate checks every rule name, severity, limit, and path, so a typo fails
// as a configuration error rather than silently enforcing nothing.
func (c Config) Validate() error {
	_, err := c.validate()
	return err
}

func (c Config) validate() (*compiledConfig, error) {
	if c.Version != 1 {
		return nil, fmt.Errorf("unsupported project config version %d", c.Version)
	}
	compiled := &compiledConfig{
		severity: make(map[string]Severity, len(registry)),
		presets:  make(map[string]compiledPreset, len(c.Presets)),
	}
	for _, rule := range registry {
		compiled.severity[rule.Name] = rule.Default
	}
	for _, rule := range sortedKeys(c.Severity) {
		if !IsRule(rule) {
			return nil, fmt.Errorf("severity names unknown rule %q", rule)
		}
		switch c.Severity[rule] {
		case SeverityOff, SeverityWarning, SeverityError:
			compiled.severity[rule] = c.Severity[rule]
		default:
			return nil, fmt.Errorf("rule %q has unknown severity %q (want off, warning, or error)", rule, c.Severity[rule])
		}
	}
	seen := make(map[string]struct{}, len(c.RequiredPaths))
	for _, required := range c.RequiredPaths {
		clean, err := cleanRequiredPath(required)
		if err != nil {
			return nil, err
		}
		if _, duplicate := seen[clean]; !duplicate {
			seen[clean] = struct{}{}
			compiled.required = append(compiled.required, clean)
		}
	}
	sort.Strings(compiled.required)
	for _, name := range sortedKeys(c.Presets) {
		if name == "" {
			return nil, errors.New("presets has an empty preset name")
		}
		policy := c.Presets[name]
		entry := compiledPreset{maxFileBytes: policy.MaxFileBytes, maxTotalBytes: policy.MaxTotalBytes}
		for _, glob := range policy.DevelopmentGlobs {
			trimmed := stripEdges(glob)
			// A comma would split into two patterns in an exclude_filter, so
			// the glob could not be offered back as the exclusion it is.
			if trimmed == "" || strings.Contains(trimmed, ",") {
				return nil, fmt.Errorf("presets.%s.development_globs entry %q must be one non-empty Godot filter pattern", name, glob)
			}
			entry.developmentGlobs = append(entry.developmentGlobs, trimmed)
			entry.development = append(entry.development, foldCase(trimmed))
		}
		limits := []struct {
			key   string
			value *int64
		}{{"max_file_bytes", policy.MaxFileBytes}, {"max_total_bytes", policy.MaxTotalBytes}}
		for _, limit := range limits {
			if limit.value != nil && *limit.value <= 0 {
				return nil, fmt.Errorf("presets.%s.%s must be a positive integer, not %d", name, limit.key, *limit.value)
			}
		}
		compiled.presets[name] = entry
	}
	return compiled, nil
}

// cleanRequiredPath accepts a literal project-relative path and returns its
// canonical logical spelling.
func cleanRequiredPath(required string) (string, error) {
	invalid := fmt.Errorf("required_paths entry %q must be a literal project-relative path", required)
	if required == "" || strings.Contains(required, "://") || strings.Contains(required, `\`) ||
		path.IsAbs(required) || filepath.IsAbs(required) {
		return "", invalid
	}
	clean := path.Clean(required)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", invalid
	}
	return clean, nil
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
