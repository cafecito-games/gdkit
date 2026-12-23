package projectcheck

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cafecito-games/gdkit/internal/failure"
)

func writePolicy(t *testing.T, root, contents string) {
	t.Helper()
	name := filepath.Join(root, filepath.FromSlash(DefaultConfigPath))
	require.NoError(t, os.MkdirAll(filepath.Dir(name), 0o755))
	require.NoError(t, os.WriteFile(name, []byte(contents), 0o644))
}

func TestLoadConfigDefaultsWhenTheImplicitFileIsAbsent(t *testing.T) {
	config, err := LoadConfig(t.TempDir(), "")
	require.NoError(t, err)
	assert.Equal(t, DefaultConfig(), config)
}

func TestLoadConfigReadsTheDocumentedPolicy(t *testing.T) {
	root := t.TempDir()
	writePolicy(t, root, `{
  "version": 1,
  "required_paths": ["addons/Example/Example.framework"],
  "severity": {"export.swift-abi-metadata": "error", "export.duplicate-resources": "warning"},
  "presets": {"Linux": {"development_globs": ["tests/*", "addons/gdtest/*", "local.cfg"],
    "max_file_bytes": 16777216, "max_total_bytes": 67108864}}
}`)
	config, err := LoadConfig(root, "")
	require.NoError(t, err)
	assert.Equal(t, []string{"addons/Example/Example.framework"}, config.RequiredPaths)
	assert.Equal(t, SeverityError, config.Severity[RuleSwiftABIMetadata])
	assert.Equal(t, int64(16777216), *config.Presets["Linux"].MaxFileBytes)
	assert.Equal(t, int64(67108864), *config.Presets["Linux"].MaxTotalBytes)
}

func TestLoadConfigResolvesAnExplicitPathAgainstTheRoot(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "ci"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "ci", "project.json"), []byte(`{"version": 1}`), 0o644))
	_, err := LoadConfig(root, "ci/project.json")
	require.NoError(t, err)
	_, err = LoadConfig(root, filepath.Join(root, "ci", "project.json"))
	require.NoError(t, err)
}

func TestLoadConfigRejectsEveryInvalidPolicy(t *testing.T) {
	tests := []struct {
		name     string
		contents string
		kind     string
		message  string
	}{
		{"invalid JSON", `{"version": 1`, failure.ConfigParse, "exactly one JSON value"},
		{"trailing content", `{"version": 1} {}`, failure.ConfigParse, "exactly one JSON value"},
		{"missing version", `{}`, failure.ConfigInvalid, "unsupported project config version 0"},
		{"unknown version", `{"version": 2}`, failure.ConfigInvalid, "unsupported project config version 2"},
		{"unknown key", `{"version": 1, "presets": {"Linux": {"max_bytes": 1}}}`, failure.ConfigUnknownKey, `unknown key "presets.Linux.max_bytes"`},
		// encoding/json matches a field name without regard to case, so these
		// would decode, and the second would silently replace the first.
		{"case-variant key", `{"version": 1, "presets": {"Linux": {"max_file_bytes": 10, "MAX_FILE_BYTES": 100}}}`,
			failure.ConfigUnknownKey, `unknown key "presets.Linux.MAX_FILE_BYTES"`},
		{"case-variant top-level key", `{"Version": 1}`, failure.ConfigUnknownKey, `unknown key "Version"`},
		{"preset policy is not an object", `{"version": 1, "presets": {"Linux": []}}`, failure.ConfigParse, "presets"},
		{"unknown top-level key", `{"version": 1, "exclude": []}`, failure.ConfigUnknownKey, `unknown key "exclude"`},
		{"duplicate key", `{"version": 1, "version": 1}`, failure.ConfigParse, `key "version" appears more than once`},
		{"duplicate nested key", `{"version": 1, "presets": {"Linux": {"max_file_bytes": 1, "max_file_bytes": 2}}}`,
			failure.ConfigParse, `key "presets.Linux.max_file_bytes" appears more than once`},
		{"duplicate preset", `{"version": 1, "presets": {"Linux": {}, "Linux": {}}}`, failure.ConfigParse, `key "presets.Linux" appears more than once`},
		{"null limit", `{"version": 1, "presets": {"Linux": {"max_file_bytes": null}}}`, failure.ConfigParse, `key "presets.Linux.max_file_bytes" must not be null`},
		{"unknown rule", `{"version": 1, "severity": {"export.nope": "error"}}`, failure.ConfigInvalid, `unknown rule "export.nope"`},
		{"invalid severity", `{"version": 1, "severity": {"export.size-budget": "fatal"}}`, failure.ConfigInvalid, `unknown severity "fatal"`},
		{"zero limit", `{"version": 1, "presets": {"Linux": {"max_file_bytes": 0}}}`, failure.ConfigInvalid, "presets.Linux.max_file_bytes must be a positive integer"},
		{"negative limit", `{"version": 1, "presets": {"Linux": {"max_total_bytes": -1}}}`, failure.ConfigInvalid, "presets.Linux.max_total_bytes must be a positive integer"},
		{"fractional limit", `{"version": 1, "presets": {"Linux": {"max_total_bytes": 1.5}}}`, failure.ConfigParse, "max_total_bytes"},
		{"string limit", `{"version": 1, "presets": {"Linux": {"max_total_bytes": "1"}}}`, failure.ConfigParse, "max_total_bytes"},
		{"empty glob", `{"version": 1, "presets": {"Linux": {"development_globs": [" "]}}}`, failure.ConfigInvalid, "development_globs"},
		{"glob holding a list", `{"version": 1, "presets": {"Linux": {"development_globs": ["a/*,b/*"]}}}`, failure.ConfigInvalid, "development_globs"},
		{"empty preset name", `{"version": 1, "presets": {"": {}}}`, failure.ConfigInvalid, "empty preset name"},
		{"absolute required path", `{"version": 1, "required_paths": ["/etc"]}`, failure.ConfigInvalid, "literal project-relative path"},
		{"escaping required path", `{"version": 1, "required_paths": ["addons/../../x"]}`, failure.ConfigInvalid, "literal project-relative path"},
		{"resource required path", `{"version": 1, "required_paths": ["res://addons"]}`, failure.ConfigInvalid, "literal project-relative path"},
		{"empty required path", `{"version": 1, "required_paths": [""]}`, failure.ConfigInvalid, "literal project-relative path"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			writePolicy(t, root, test.contents)
			_, err := LoadConfig(root, "")
			require.ErrorContains(t, err, test.message)
			labelled, ok := failure.Of(err)
			require.True(t, ok)
			assert.Equal(t, test.kind, labelled.Kind)
		})
	}
}

func TestLoadConfigRejectsAMissingExplicitFile(t *testing.T) {
	_, err := LoadConfig(t.TempDir(), "ci/project.json")
	require.Error(t, err)
	labelled, ok := failure.Of(err)
	require.True(t, ok)
	assert.Equal(t, failure.ConfigRead, labelled.Kind)
}

// A policy written for a newer gdkit carries both the floor and the syntax
// that needed it, so the floor has to be what the reader is told about.
func TestLoadConfigReportsTheMinimumVersionBeforeAnUnknownKey(t *testing.T) {
	previous := detectedVersion
	detectedVersion = func() string { return "0.1.0" }
	t.Cleanup(func() { detectedVersion = previous })

	root := t.TempDir()
	writePolicy(t, root, `{"version": 1, "minimum_gdkit_version": "9.0.0", "from_the_future": true}`)
	_, err := LoadConfig(root, "")
	require.Error(t, err)
	labelled, ok := failure.Of(err)
	require.True(t, ok)
	assert.Equal(t, failure.ConfigVersionFloor, labelled.Kind)

	writePolicy(t, root, `{"version": 1, "minimum_gdkit_version": "0.1.0"}`)
	_, err = LoadConfig(root, "")
	require.NoError(t, err)
}

func TestRegistryIsSortedAndComplete(t *testing.T) {
	var names []string
	for _, rule := range Rules() {
		names = append(names, rule.Name)
		assert.NotEmpty(t, rule.Summary)
	}
	assert.Equal(t, []string{RuleDevelopmentFiles, RuleDuplicateResources, RuleSizeBudget, RuleSwiftABIMetadata}, names)
	assert.True(t, IsRule(RuleSizeBudget))
	assert.False(t, IsRule("export.nope"))
}
