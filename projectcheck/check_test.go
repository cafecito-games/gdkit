package projectcheck

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cafecito-games/gdkit/internal/failure"
	"github.com/cafecito-games/gdkit/project"
)

const (
	abiContents     = "{\"sample\":\"compiler metadata\"}\n"
	runtimeContents = "{\"items\": []}\n"
	kitDirectory    = "addons/Example/Example.framework"
	abiFile         = "Modules/Example.swiftmodule/arm64-apple-macos.abi.json"
	abiExclusion    = "addons/**/Modules/*.swiftmodule/*.abi.json"
)

type presetFixture struct {
	name, platform, mode, include, exclude string
}

func presetsDocument(presets ...presetFixture) string {
	var document strings.Builder
	for index, current := range presets {
		mode := current.mode
		if mode == "" {
			mode = exportAllResources
		}
		platform := current.platform
		if platform == "" {
			platform = "Linux"
		}
		fmt.Fprintf(&document, "[preset.%d]\n\nname=%q\nplatform=%q\nexport_filter=%q\ninclude_filter=%q\nexclude_filter=%q\n\n[preset.%d.options]\n\nbinary_format/embed_pck=false\n\n",
			index, current.name, platform, mode, current.include, current.exclude, index)
	}
	return document.String()
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, contents := range files {
		absolute := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(absolute), 0o755))
		require.NoError(t, os.WriteFile(absolute, []byte(contents), 0o644))
	}
}

// frameworkProject is the issue's reproduction: one Swift ABI file reachable
// at three logical paths through a macOS framework's directory links, one
// independent runtime JSON file, and a .gdkitignore that must hide nothing.
func frameworkProject(t *testing.T, presets ...presetFixture) string {
	t.Helper()
	root := t.TempDir()
	if len(presets) == 0 {
		presets = []presetFixture{{name: "Linux"}}
	}
	writeTree(t, root, map[string]string{
		"project.godot":                         "config_version=5\n\n[application]\n\nconfig/name=\"Fixture\"\n",
		"export_presets.cfg":                    presetsDocument(presets...),
		kitDirectory + "/Versions/A/" + abiFile: abiContents,
		"content/runtime.json":                  runtimeContents,
		".gdkitignore":                          "addons/\n",
	})
	require.NoError(t, os.Symlink("A", filepath.Join(root, filepath.FromSlash(kitDirectory), "Versions", "Current")))
	require.NoError(t, os.Symlink(filepath.Join("Versions", "Current", "Modules"),
		filepath.Join(root, filepath.FromSlash(kitDirectory), "Modules")))
	return root
}

func check(t *testing.T, root string, config Config, options Options) (Report, error) {
	t.Helper()
	checker, err := NewChecker(config)
	require.NoError(t, err)
	inventory, err := project.LoadExportInventory(root)
	require.NoError(t, err)
	return checker.Check(inventory, options)
}

func mustCheck(t *testing.T, root string, config Config, options Options) Report {
	t.Helper()
	report, err := check(t, root, config, options)
	require.NoError(t, err)
	return report
}

func rulesOf(report Report) []string {
	rules := make([]string, 0, len(report.Diagnostics))
	for _, diagnostic := range report.Diagnostics {
		rules = append(rules, diagnostic.Preset+":"+diagnostic.Rule)
	}
	return rules
}

func withSeverity(severity map[string]Severity) Config {
	config := DefaultConfig()
	config.Severity = severity
	return config
}

func limit(value int64) *int64 { return &value }

var abiPaths = []string{
	kitDirectory + "/" + abiFile,
	kitDirectory + "/Versions/A/" + abiFile,
	kitDirectory + "/Versions/Current/" + abiFile,
}

func TestFixtureReportsOneSwiftWarningOverThreePaths(t *testing.T) {
	report := mustCheck(t, frameworkProject(t), DefaultConfig(), Options{})
	require.Len(t, report.Diagnostics, 1)
	diagnostic := report.Diagnostics[0]
	assert.Equal(t, RuleSwiftABIMetadata, diagnostic.Rule)
	assert.Equal(t, SeverityWarning, diagnostic.Severity)
	assert.Equal(t, "Linux", diagnostic.Preset)
	assert.Equal(t, abiPaths, diagnostic.Paths)
	assert.Equal(t, 3, diagnostic.Count)
	assert.Equal(t, int64(93), diagnostic.SourceBytes)
	assert.Equal(t, "3 Swift ABI files could add 93 bytes to this pack.", diagnostic.Message)
	assert.Equal(t, "Consider adding "+abiExclusion+" to exclude_filter.", diagnostic.Suggestion)
	assert.Equal(t, []CheckedPreset{{Name: "Linux", Platform: "Linux", CandidateCount: 4, SourceBytes: 107}}, report.CheckedPresets)
	assert.Empty(t, report.SkippedPresets)
	assert.False(t, report.Failed())
}

func TestDuplicatesAreOptInAndReportRedundantBytes(t *testing.T) {
	root := frameworkProject(t)
	report := mustCheck(t, root, withSeverity(map[string]Severity{RuleDuplicateResources: SeverityWarning}), Options{})
	require.Equal(t, []string{"Linux:" + RuleDuplicateResources, "Linux:" + RuleSwiftABIMetadata}, rulesOf(report))
	duplicate := report.Diagnostics[0]
	assert.Equal(t, abiPaths, duplicate.Paths)
	assert.Equal(t, int64(93), duplicate.SourceBytes)
	require.NotNil(t, duplicate.RedundantBytes)
	assert.Equal(t, int64(62), *duplicate.RedundantBytes)
	// The totals describe the selection, not the rules that read it.
	assert.Equal(t, int64(107), report.CheckedPresets[0].SourceBytes)
	assert.Equal(t, 4, report.CheckedPresets[0].CandidateCount)
}

func TestExcludingTheMetadataClearsBothFindingsAndKeepsRuntimeData(t *testing.T) {
	duplicates := withSeverity(map[string]Severity{RuleDuplicateResources: SeverityWarning})
	for _, exclusion := range []string{
		abiExclusion,
		"res://addons/**/Modules/*.swiftmodule/*.abi.json",
		"  ADDONS/*/modules/*.SWIFTMODULE/*.abi.json , ",
		"*.abi.json",
	} {
		t.Run(exclusion, func(t *testing.T) {
			root := frameworkProject(t, presetFixture{name: "Linux", exclude: exclusion}, presetFixture{name: "Android", platform: "Android"})
			report := mustCheck(t, root, duplicates, Options{})
			// The second preset is unfiltered and still reports, and nothing
			// about Apple files depends on the platform being Apple's.
			assert.Equal(t, []string{"Android:" + RuleDuplicateResources, "Android:" + RuleSwiftABIMetadata}, rulesOf(report))
			assert.Equal(t, []CheckedPreset{
				{Name: "Linux", Platform: "Linux", CandidateCount: 1, SourceBytes: 14},
				{Name: "Android", Platform: "Android", CandidateCount: 4, SourceBytes: 107},
			}, report.CheckedPresets)
		})
	}
}

func TestSelectingOnePresetNeverCombinesItsTotalsWithAnother(t *testing.T) {
	root := frameworkProject(t, presetFixture{name: "Linux", exclude: abiExclusion}, presetFixture{name: "Android"},
		presetFixture{name: "Scenes", mode: "scenes"})
	report := mustCheck(t, root, DefaultConfig(), Options{Preset: "Linux"})
	assert.Equal(t, []CheckedPreset{{Name: "Linux", Platform: "Linux", CandidateCount: 1, SourceBytes: 14}}, report.CheckedPresets)
	assert.Equal(t, []SkippedPreset{
		{Name: "Android", Reason: ReasonNotSelected}, {Name: "Scenes", Reason: ReasonNotSelected},
	}, report.SkippedPresets)
	assert.Empty(t, report.Diagnostics)
}

func TestRegularCopiesAndAliasesReportEquivalentDuplicates(t *testing.T) {
	duplicates := withSeverity(map[string]Severity{RuleDuplicateResources: SeverityWarning, RuleSwiftABIMetadata: SeverityOff})
	aliases := mustCheck(t, frameworkProject(t), duplicates, Options{})

	copies := t.TempDir()
	files := map[string]string{
		"project.godot":        "config_version=5\n",
		"export_presets.cfg":   presetsDocument(presetFixture{name: "Linux"}),
		"content/runtime.json": runtimeContents,
	}
	for _, path := range abiPaths {
		files[path] = abiContents
	}
	writeTree(t, copies, files)
	assert.Equal(t, aliases, mustCheck(t, copies, duplicates, Options{}))
}

func TestEqualSizeDifferentContentsAndEmptyFilesAreNotDuplicates(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"project.godot":      "config_version=5\n",
		"export_presets.cfg": presetsDocument(presetFixture{name: "Linux"}),
		"data/a.json":        "{\"value\": 1}\n",
		"data/b.json":        "{\"value\": 2}\n",
		"data/c.json":        "{\"value\": 1}\n",
		"data/empty_a.json":  "",
		"data/empty_b.json":  "",
		"data/lone.json":     "{\"lone\": true, \"padding\": 1}\n",
	})
	report := mustCheck(t, root, withSeverity(map[string]Severity{RuleDuplicateResources: SeverityError}), Options{})
	require.Len(t, report.Diagnostics, 1)
	assert.Equal(t, []string{"data/a.json", "data/c.json"}, report.Diagnostics[0].Paths)
	assert.Equal(t, int64(13), *report.Diagnostics[0].RedundantBytes)
	assert.True(t, report.Failed())
}

func TestOrdinaryJSONNamingAnABIPathIsNotSwiftMetadata(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"project.godot":        "config_version=5\n",
		"export_presets.cfg":   presetsDocument(presetFixture{name: "Linux"}),
		"content/index.json":   "{\"path\": \"addons/E/E.framework/Modules/E.swiftmodule/arm64.abi.json\"}\n",
		"content/api.abi.json": "{}\n",
	})
	report := mustCheck(t, root, DefaultConfig(), Options{})
	assert.Empty(t, report.Diagnostics)
	assert.Equal(t, 2, report.CheckedPresets[0].CandidateCount)
}

func TestSwiftSuggestionIsOfferedOnlyWhenItRemovesExactlyTheFindings(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"project.godot":                             "config_version=5\n",
		"export_presets.cfg":                        presetsDocument(presetFixture{name: "Linux"}),
		"addons/E/Modules/E.swiftmodule/x.abi.json": "{}\n",
		// Every candidate exclusion also reaches this file, which is not
		// compiler output and may well be loaded.
		"addons/E/Modules/E.swiftmodule/data/notes.abi.json": "{}\n",
	})
	report := mustCheck(t, root, DefaultConfig(), Options{})
	require.Len(t, report.Diagnostics, 1)
	assert.Equal(t, []string{"addons/E/Modules/E.swiftmodule/x.abi.json"}, report.Diagnostics[0].Paths)
	assert.Empty(t, report.Diagnostics[0].Suggestion)

	outside := t.TempDir()
	writeTree(t, outside, map[string]string{
		"project.godot":      "config_version=5\n",
		"export_presets.cfg": presetsDocument(presetFixture{name: "Linux"}),
		"vendor/E.framework/Modules/E.swiftmodule/x.abi.json": "{}\n",
	})
	report = mustCheck(t, outside, DefaultConfig(), Options{})
	require.Len(t, report.Diagnostics, 1)
	assert.Equal(t, "Consider adding **/Modules/*.swiftmodule/*.abi.json to exclude_filter.", report.Diagnostics[0].Suggestion)
}

func TestSelectionFollowsTheExportersFilterOrder(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"project.godot":        "config_version=5\n",
		"export_presets.cfg":   presetsDocument(presetFixture{name: "Linux", include: "docs/*, *.txt ,RES://LOCAL.CFG", exclude: "docs/draft.*,res://Art/?ig.png"}),
		"main.gd":              "extends Node\n",
		"Main.TSCN":            "[gd_scene format=3]\n",
		"art/big.png":          "PNG!",
		"art/big.png.import":   "[remap]\n",
		"art/small.png":        "PN",
		"icon.ICO":             "ICO",
		"plugin.gdextension":   "[configuration]\n",
		"docs/guide.md":        "guide\n",
		"docs/draft.md":        "draft\n",
		"notes.txt":            "notes\n",
		"local.cfg":            "[x]\n",
		"other.cfg":            "[y]\n",
		"README.md":            "readme\n",
		"content/.hidden.json": "{}\n",
		".hidden/data.json":    "{}\n",
		"ignored/.gdignore":    "",
		"ignored/data.json":    "{}\n",
		"ignored/notes.txt":    "x\n",
		"nested/project.godot": "config_version=5\n",
		"nested/data.json":     "{}\n",
		"docs/art.png.import":  "[remap]\n",
	})
	checker, err := NewChecker(DefaultConfig())
	require.NoError(t, err)
	inventory, err := project.LoadExportInventory(root)
	require.NoError(t, err)
	presets, err := parsePresets(inventory.Presets)
	require.NoError(t, err)
	var selected []string
	for _, file := range checker.selectFiles(inventory, presets[0]) {
		selected = append(selected, file.Path)
	}
	assert.Equal(t, []string{
		"Main.TSCN", "art/small.png", "docs/guide.md", "icon.ICO", "local.cfg", "main.gd", "notes.txt", "plugin.gdextension",
	}, selected)
}

func TestAnIncludeFilterCanPackAHiddenFileTheScanPassesOver(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"project.godot":        "config_version=5\n",
		"export_presets.cfg":   presetsDocument(presetFixture{name: "Linux", include: "content/*"}),
		"content/.hidden.json": "{}\n",
	})
	report := mustCheck(t, root, DefaultConfig(), Options{})
	assert.Equal(t, 1, report.CheckedPresets[0].CandidateCount)
}

func TestDevelopmentPolicyAffectsOnlyTheNamedPreset(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"project.godot":      "config_version=5\n",
		"export_presets.cfg": presetsDocument(presetFixture{name: "Linux", include: "local.cfg"}, presetFixture{name: "Debug", include: "local.cfg"}),
		"tests/unit/a.gd":    "extends Node\n",
		"tests/b.gd":         "extends Node\n",
		"src/main.gd":        "extends Node\n",
		"local.cfg":          "[x]\n",
		"unselected.cfg":     "[y]\n",
	})
	config := DefaultConfig()
	config.Presets = map[string]PresetPolicy{"Linux": {DevelopmentGlobs: []string{"addons/gdtest/*", "TESTS/*", "local.cfg", "*.cfg"}}}
	report := mustCheck(t, root, config, Options{})
	require.Equal(t, []string{"Linux:" + RuleDevelopmentFiles}, rulesOf(report))
	diagnostic := report.Diagnostics[0]
	// A glob classifies what the preset already selects; unselected.cfg
	// matches *.cfg and is not added.
	assert.Equal(t, []string{"local.cfg", "tests/b.gd", "tests/unit/a.gd"}, diagnostic.Paths)
	assert.Equal(t, int64(4+13+13), diagnostic.SourceBytes)
	assert.Equal(t, "3 development files could add 30 bytes to this pack.", diagnostic.Message)
	assert.Equal(t, "Consider adding TESTS/*,local.cfg to exclude_filter.", diagnostic.Suggestion)
	for _, checked := range report.CheckedPresets {
		assert.Equal(t, 4, checked.CandidateCount, checked.Name)
	}
}

func TestNoDevelopmentGlobsMeansNoDevelopmentFindings(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"project.godot":       "config_version=5\n",
		"export_presets.cfg":  presetsDocument(presetFixture{name: "Debug"}),
		"tests/test_thing.gd": "extends Node\n",
		"addons/gut/gut.gd":   "extends Node\n",
	})
	assert.Empty(t, mustCheck(t, root, DefaultConfig(), Options{}).Diagnostics)
}

func TestSizeBudgetPassesAtTheLimitAndFailsOneByteOver(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"project.godot":      "config_version=5\n",
		"export_presets.cfg": presetsDocument(presetFixture{name: "Linux"}, presetFixture{name: "Other"}),
		"data/a.json":        strings.Repeat("a", 10),
		"data/b.json":        strings.Repeat("b", 11),
	})
	budget := func(file, total *int64) Config {
		config := DefaultConfig()
		config.Presets = map[string]PresetPolicy{"Linux": {MaxFileBytes: file, MaxTotalBytes: total}}
		return config
	}
	assert.Empty(t, mustCheck(t, root, budget(limit(11), limit(21)), Options{}).Diagnostics)
	assert.Empty(t, mustCheck(t, root, budget(nil, nil), Options{}).Diagnostics)

	report := mustCheck(t, root, budget(limit(10), limit(20)), Options{})
	require.Len(t, report.Diagnostics, 2)
	total, file := report.Diagnostics[0], report.Diagnostics[1]
	assert.Equal(t, RuleSizeBudget, total.Rule)
	assert.Equal(t, []string{}, total.Paths)
	assert.Equal(t, 2, total.Count)
	assert.Equal(t, int64(21), total.SourceBytes)
	assert.Equal(t, int64(20), *total.LimitBytes)
	assert.Equal(t, int64(1), *total.ExcessBytes)
	assert.Equal(t, "The preset selects 21 bytes, 1 byte over its total limit of 20 bytes.", total.Message)
	assert.Equal(t, []string{"data/b.json"}, file.Paths)
	assert.Equal(t, int64(11), file.SourceBytes)
	assert.Equal(t, int64(10), *file.LimitBytes)
	assert.Equal(t, int64(1), *file.ExcessBytes)

	report = mustCheck(t, root, budget(limit(9), nil), Options{})
	assert.Equal(t, [][]string{{"data/a.json"}, {"data/b.json"}}, [][]string{report.Diagnostics[0].Paths, report.Diagnostics[1].Paths})
}

func TestSeverityAppliesDefaultsThenPolicyThenDisable(t *testing.T) {
	root := frameworkProject(t)
	config := withSeverity(map[string]Severity{RuleSwiftABIMetadata: SeverityError, RuleDuplicateResources: SeverityWarning})
	report := mustCheck(t, root, config, Options{})
	assert.True(t, report.Failed())
	assert.Equal(t, SeverityError, report.Diagnostics[1].Severity)

	report = mustCheck(t, root, config, Options{Disable: []string{RuleSwiftABIMetadata}})
	assert.Equal(t, []string{"Linux:" + RuleDuplicateResources}, rulesOf(report))
	assert.False(t, report.Failed())
	assert.Equal(t, int64(107), report.CheckedPresets[0].SourceBytes)

	report = mustCheck(t, root, withSeverity(map[string]Severity{RuleSwiftABIMetadata: SeverityOff}), Options{})
	assert.Empty(t, report.Diagnostics)

	_, err := check(t, root, config, Options{Disable: []string{"export.nope"}})
	require.ErrorContains(t, err, `unknown rule "export.nope"`)
}

// A disabled rule turns off only itself: the inputs are still validated.
func TestADisabledRuleCannotMaskInvalidInputs(t *testing.T) {
	root := frameworkProject(t, presetFixture{name: "Linux", mode: "resources"})
	_, err := check(t, root, DefaultConfig(), Options{Disable: []string{
		RuleSwiftABIMetadata, RuleDuplicateResources, RuleDevelopmentFiles, RuleSizeBudget,
	}})
	require.ErrorContains(t, err, `"Linux" (export_filter "resources")`)
}

func TestByteTotalsFailRatherThanWrap(t *testing.T) {
	checker, err := NewChecker(DefaultConfig())
	require.NoError(t, err)
	inventory := &project.ExportInventory{
		Manifest: []byte("config_version=5\n"),
		Presets:  []byte(presetsDocument(presetFixture{name: "Linux"})),
		Files:    []project.ExportFile{{Path: "a.json", Size: math.MaxInt64}, {Path: "b.json", Size: 1}},
	}
	_, err = checker.Check(inventory, Options{})
	require.ErrorContains(t, err, `preset "Linux": source byte total overflows at b.json`)
	labelled, ok := failure.Of(err)
	require.True(t, ok)
	assert.Equal(t, failure.AnalysisFailed, labelled.Kind)
}

func TestPresetDocumentFailuresNameTheOffendingKey(t *testing.T) {
	header := "[preset.0]\nname=\"Linux\"\nexport_filter=\"all_resources\"\n"
	tests := []struct {
		name     string
		presets  string
		manifest string
		message  string
		key      string
	}{
		{name: "no presets", presets: "[other]\nkey=1\n", message: "declares no export presets"},
		{name: "empty file", presets: "", message: "declares no export presets"},
		{name: "unparseable", presets: "[preset.0\nname=", message: "parse export_presets.cfg"},
		{name: "repeated section", presets: header + "[preset.0]\nplatform=\"Linux\"\n", message: "section [preset.0] appears more than once", key: "preset.0"},
		{name: "repeated key", presets: header + "name=\"Other\"\n", message: `key "name" is assigned more than once in [preset.0]`, key: "preset.0.name"},
		{name: "numbering gap", presets: header + "[preset.2]\nname=\"Later\"\nexport_filter=\"all_resources\"\n", message: "[preset.1] is missing but [preset.2] exists", key: "preset.1"},
		{name: "numbering starts late", presets: "[preset.1]\nname=\"Linux\"\nexport_filter=\"all_resources\"\n", message: "[preset.0] is missing", key: "preset.0"},
		{name: "non-canonical index", presets: header + "[preset.01]\nname=\"Later\"\nexport_filter=\"all_resources\"\n", message: "[preset.01] is not a preset index Godot reads", key: "preset.01"},
		{name: "duplicate name", presets: header + "[preset.1]\nname=\"Linux\"\nexport_filter=\"all_resources\"\n", message: `[preset.0] and [preset.1] are both named "Linux"`, key: "preset.1.name"},
		{name: "missing name", presets: "[preset.0]\nexport_filter=\"all_resources\"\n", message: "[preset.0] has no name", key: "preset.0.name"},
		{name: "empty name", presets: "[preset.0]\nname=\"\"\nexport_filter=\"all_resources\"\n", message: "empty name", key: "preset.0.name"},
		{name: "name is not a string", presets: "[preset.0]\nname=3\nexport_filter=\"all_resources\"\n", message: "name in [preset.0] must be a string", key: "preset.0.name"},
		{name: "missing mode", presets: "[preset.0]\nname=\"Linux\"\n", message: "[preset.0] has no export_filter", key: "preset.0.export_filter"},
		{name: "filter is not a string", presets: header + "exclude_filter=[\"*.json\"]\n", message: "exclude_filter in [preset.0] must be a string", key: "preset.0.exclude_filter"},
		{name: "include is not a string", presets: header + "include_filter=true\n", message: "include_filter in [preset.0] must be a string", key: "preset.0.include_filter"},
		{name: "manifest repeats a key", presets: header, manifest: "[application]\nconfig/name=\"A\"\nconfig/name=\"B\"\n", message: `project.godot: key "config/name" is assigned more than once`, key: "application.config/name"},
		{name: "manifest repeats a section", presets: header, manifest: "[application]\n[application]\n", message: "project.godot: section [application] appears more than once", key: "application"},
		{name: "manifest empty", presets: header, manifest: "", message: "project.godot is empty"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manifest := "config_version=5\n"
			if strings.HasPrefix(test.name, "manifest") {
				manifest = test.manifest
			}
			root := t.TempDir()
			writeTree(t, root, map[string]string{"project.godot": manifest, "export_presets.cfg": test.presets})
			_, err := check(t, root, DefaultConfig(), Options{})
			require.ErrorContains(t, err, test.message)
			labelled, ok := failure.Of(err)
			require.True(t, ok)
			assert.Equal(t, failure.ProjectLoad, labelled.Kind)
			assert.Equal(t, test.key, labelled.Key)
		})
	}
}

// Godot trims a filter entry of characters up to the space and no others, so a
// non-breaking space stays in the pattern and the exclusion matches nothing.
func TestAnExclusionGodotWouldNotApplyIsNotApplied(t *testing.T) {
	root := frameworkProject(t, presetFixture{name: "Linux", exclude: "tests/*,\u00a0*.abi.json"})
	report := mustCheck(t, root, DefaultConfig(), Options{})
	assert.Equal(t, 4, report.CheckedPresets[0].CandidateCount)
	assert.Equal(t, []string{"Linux:" + RuleSwiftABIMetadata}, rulesOf(report))

	root = frameworkProject(t, presetFixture{name: "Linux", exclude: "tests/*,\t *.abi.json\r"})
	assert.Equal(t, 1, mustCheck(t, root, DefaultConfig(), Options{}).CheckedPresets[0].CandidateCount)
}

func TestMissingFiltersMeanEmptyFilters(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"project.godot":      "config_version=5\n",
		"export_presets.cfg": "[preset.0]\nname=\"Linux\"\nexport_filter=\"all_resources\"\n",
		"data.json":          "{}\n",
	})
	report := mustCheck(t, root, DefaultConfig(), Options{})
	assert.Equal(t, []CheckedPreset{{Name: "Linux", Platform: "", CandidateCount: 1, SourceBytes: 3}}, report.CheckedPresets)
}

func TestEveryUnassessedSelectedPresetFailsTheRun(t *testing.T) {
	root := frameworkProject(t, presetFixture{name: "Linux"}, presetFixture{name: "Scenes", mode: "scenes"},
		presetFixture{name: "Picked", mode: "resources"})
	_, err := check(t, root, DefaultConfig(), Options{})
	require.ErrorContains(t, err, `"Scenes" (export_filter "scenes"), "Picked" (export_filter "resources")`)
	labelled, ok := failure.Of(err)
	require.True(t, ok)
	assert.Equal(t, failure.AnalysisFailed, labelled.Kind)

	_, err = check(t, root, DefaultConfig(), Options{Preset: "Scenes"})
	require.ErrorContains(t, err, `"Scenes" (export_filter "scenes")`)
	assert.NotContains(t, err.Error(), "Picked")
}

func TestPresetSelectionIsExactAndCaseSensitive(t *testing.T) {
	root := frameworkProject(t)
	for _, name := range []string{"linux", "Linu", "Windows"} {
		_, err := check(t, root, DefaultConfig(), Options{Preset: name})
		require.ErrorContains(t, err, fmt.Sprintf("--preset %q names no preset", name))
		labelled, ok := failure.Of(err)
		require.True(t, ok)
		assert.Equal(t, failure.UsageArguments, labelled.Kind)
	}
}

func TestAStalePolicyPresetFailsEvenWhenAnotherPresetIsSelected(t *testing.T) {
	root := frameworkProject(t)
	config := DefaultConfig()
	config.Presets = map[string]PresetPolicy{"Renamed": {MaxTotalBytes: limit(1)}}
	_, err := check(t, root, config, Options{Preset: "Linux"})
	require.ErrorContains(t, err, `project config names preset "Renamed"`)
	labelled, ok := failure.Of(err)
	require.True(t, ok)
	assert.Equal(t, failure.ConfigInvalid, labelled.Kind)
	assert.Equal(t, "presets.Renamed", labelled.Key)
}

func TestRequiredPathsMustBeInTheTreeGodotScans(t *testing.T) {
	root := frameworkProject(t)
	writeTree(t, root, map[string]string{"ignored/.gdignore": "", "ignored/kit/data.json": "{}\n"})
	config := DefaultConfig()
	config.RequiredPaths = []string{kitDirectory, kitDirectory + "/Versions/Current/", "content/runtime.json", "./content"}
	mustCheck(t, root, config, Options{})

	for _, missing := range []string{"addons/Absent", "content/absent.json", "ignored/kit", ".godot"} {
		config.RequiredPaths = []string{kitDirectory, missing}
		_, err := check(t, root, config, Options{})
		require.ErrorContains(t, err, "required path "+missing+" is missing")
		labelled, ok := failure.Of(err)
		require.True(t, ok)
		assert.Equal(t, failure.ProjectLoad, labelled.Kind)
		assert.Equal(t, missing, labelled.Path)
	}
}

// A report says a preset would pack these bytes, so a selected file nobody can
// read fails the run whether or not any rule needs its contents.
func TestAnUnreadableSelectedFileFailsTheRun(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads every file")
	}
	for name, config := range map[string]Config{
		"default rules":   DefaultConfig(),
		"with duplicates": withSeverity(map[string]Severity{RuleDuplicateResources: SeverityWarning}),
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeTree(t, root, map[string]string{
				"project.godot":        "config_version=5\n",
				"export_presets.cfg":   presetsDocument(presetFixture{name: "Linux"}, presetFixture{name: "Slim", exclude: "data/b.json"}),
				"data/a.json":          "{\"value\": 1}\n",
				"data/b.json":          "{\"value\": 1}\n",
				"notes/unselected.txt": "x\n",
			})
			require.NoError(t, os.Chmod(filepath.Join(root, "data", "b.json"), 0o000))
			require.NoError(t, os.Chmod(filepath.Join(root, "notes", "unselected.txt"), 0o000))
			_, err := check(t, root, config, Options{})
			require.ErrorContains(t, err, "read data/b.json")
			assert.NotContains(t, err.Error(), root)
			labelled, ok := failure.Of(err)
			require.True(t, ok)
			assert.Equal(t, failure.ProjectLoad, labelled.Kind)
			assert.Equal(t, "data/b.json", labelled.Path)
			// A preset that does not select the file is not about it, and an
			// unreadable file no preset selects is nobody's evidence.
			mustCheck(t, root, config, Options{Preset: "Slim"})
		})
	}
}

func TestEvidenceThatChangedAfterDiscoveryFailsTheRun(t *testing.T) {
	changes := map[string]struct {
		change  func(t *testing.T, root string)
		message string
	}{
		"selected file grew": {func(t *testing.T, root string) {
			require.NoError(t, os.WriteFile(filepath.Join(root, "data", "a.json"), []byte("{\"value\": 1, \"more\": 2}\n"), 0o644))
		}, "read data/a.json: changed during the scan"},
		"selected file removed": {func(t *testing.T, root string) {
			require.NoError(t, os.Remove(filepath.Join(root, "data", "a.json")))
		}, "read data/a.json"},
		"presets rewritten": {func(t *testing.T, root string) {
			require.NoError(t, os.WriteFile(filepath.Join(root, "export_presets.cfg"),
				[]byte(presetsDocument(presetFixture{name: "Linux", exclude: "*"})), 0o644))
		}, "read export_presets.cfg: changed during the scan"},
		"manifest removed": {func(t *testing.T, root string) {
			require.NoError(t, os.Remove(filepath.Join(root, "project.godot")))
		}, "read project.godot"},
	}
	for name, test := range changes {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeTree(t, root, map[string]string{
				"project.godot":      "config_version=5\n",
				"export_presets.cfg": presetsDocument(presetFixture{name: "Linux"}),
				"data/a.json":        "{\"value\": 1}\n",
			})
			checker, err := NewChecker(DefaultConfig())
			require.NoError(t, err)
			inventory, err := project.LoadExportInventory(root)
			require.NoError(t, err)
			test.change(t, root)
			_, err = checker.Check(inventory, Options{})
			require.ErrorContains(t, err, test.message)
			labelled, ok := failure.Of(err)
			require.True(t, ok)
			assert.Equal(t, failure.ProjectLoad, labelled.Kind)
		})
	}
}

func TestAMountRetargetedDuringTheCheckFailsTheRun(t *testing.T) {
	root := t.TempDir()
	first, second := t.TempDir(), t.TempDir()
	writeTree(t, root, map[string]string{
		"project.godot":      "config_version=5\n",
		"export_presets.cfg": presetsDocument(presetFixture{name: "Linux"}),
	})
	link := filepath.Join(root, "mounted")
	require.NoError(t, os.Symlink(first, link))
	checker, err := NewChecker(DefaultConfig())
	require.NoError(t, err)
	inventory, err := project.LoadExportInventory(root)
	require.NoError(t, err)
	require.NoError(t, os.Remove(link))
	require.NoError(t, os.Symlink(second, link))
	_, err = checker.Check(inventory, Options{})
	require.ErrorContains(t, err, "verify mount mounted")
}

// treeState is every entry under root with its type, link target, and
// content, so a comparison proves a run wrote, removed, and retargeted nothing.
func treeState(t *testing.T, root string) map[string]string {
	t.Helper()
	state := make(map[string]string)
	require.NoError(t, filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		require.NoError(t, err)
		relative, err := filepath.Rel(root, name)
		require.NoError(t, err)
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(name)
			require.NoError(t, err)
			state[relative] = "link:" + target
		case entry.IsDir():
			state[relative] = "directory"
		default:
			data, err := os.ReadFile(name)
			require.NoError(t, err)
			info, err := entry.Info()
			require.NoError(t, err)
			state[relative] = fmt.Sprintf("file:%x:%s", sha256.Sum256(data), info.ModTime())
		}
		return nil
	}))
	return state
}

func TestCheckIsReadOnlyAndRepeatable(t *testing.T) {
	root := frameworkProject(t, presetFixture{name: "Linux"}, presetFixture{name: "Android", platform: "Android", exclude: "content/*"})
	config := withSeverity(map[string]Severity{RuleDuplicateResources: SeverityError})
	config.Presets = map[string]PresetPolicy{"Linux": {MaxFileBytes: limit(20), MaxTotalBytes: limit(50), DevelopmentGlobs: []string{"content/*"}}}
	before := treeState(t, root)

	first, err := json.Marshal(mustCheck(t, root, config, Options{}))
	require.NoError(t, err)
	second, err := json.Marshal(mustCheck(t, root, config, Options{}))
	require.NoError(t, err)
	assert.JSONEq(t, string(first), string(second))
	assert.Equal(t, string(first), string(second))

	report := mustCheck(t, root, config, Options{})
	assert.True(t, sort.SliceIsSorted(report.Diagnostics, func(i, j int) bool {
		left, right := report.Diagnostics[i], report.Diagnostics[j]
		if left.Preset != right.Preset {
			return left.Preset < right.Preset
		}
		if left.Rule != right.Rule {
			return left.Rule < right.Rule
		}
		return firstPath(left) < firstPath(right)
	}))

	// A failed run is read-only too.
	config.RequiredPaths = []string{"addons/Absent"}
	_, err = check(t, root, config, Options{})
	require.Error(t, err)
	assert.Equal(t, before, treeState(t, root))
}

// The same files at another location and created in another order produce the
// same report.
func TestReportDoesNotDependOnCheckoutLocationOrCreationOrder(t *testing.T) {
	files := []string{"data/a.json", "data/b.json", "data/c.json", "z.json", "a.json"}
	build := func(order []string) string {
		root := filepath.Join(t.TempDir(), "nested", "checkout")
		writeTree(t, root, map[string]string{
			"project.godot":      "config_version=5\n",
			"export_presets.cfg": presetsDocument(presetFixture{name: "Linux"}),
		})
		for _, name := range order {
			writeTree(t, root, map[string]string{name: "{\"same\": true}\n"})
		}
		return root
	}
	reversed := make([]string, len(files))
	for index, name := range files {
		reversed[len(files)-1-index] = name
	}
	config := withSeverity(map[string]Severity{RuleDuplicateResources: SeverityWarning})
	assert.Equal(t, mustCheck(t, build(files), config, Options{}), mustCheck(t, build(reversed), config, Options{}))
}

func TestEmptyReportCollectionsEncodeAsArrays(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"project.godot":      "config_version=5\n",
		"export_presets.cfg": presetsDocument(presetFixture{name: "Linux"}),
	})
	encoded, err := json.Marshal(mustCheck(t, root, DefaultConfig(), Options{}))
	require.NoError(t, err)
	assert.JSONEq(t, `{"checked_presets":[{"name":"Linux","platform":"Linux","candidate_count":0,"source_bytes":0}],"skipped_presets":[],"diagnostics":[]}`, string(encoded))
}
