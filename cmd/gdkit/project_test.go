package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cafecito-games/gdkit/internal/failure"
	"github.com/cafecito-games/gdkit/projectcheck"
)

const (
	exportKit          = "addons/Example/Example.framework"
	exportABIFile      = "Modules/Example.swiftmodule/arm64-apple-macos.abi.json"
	exportABIExclusion = "addons/**/Modules/*.swiftmodule/*.abi.json"
)

func exportPreset(index string, name, platform, mode, include, exclude string) string {
	return "[preset." + index + "]\n\nname=\"" + name + "\"\nplatform=\"" + platform + "\"\nrunnable=false\n" +
		"export_filter=\"" + mode + "\"\ninclude_filter=\"" + include + "\"\nexclude_filter=\"" + exclude + "\"\n" +
		"export_path=\"\"\n\n[preset." + index + ".options]\n\n"
}

// exportProject is the issue's reproduction with one unfiltered Linux preset.
func exportProject(t *testing.T, presets string) string {
	t.Helper()
	root := t.TempDir()
	if presets == "" {
		presets = exportPreset("0", "Linux", "Linux", "all_resources", "", "")
	}
	writeCLIFile(t, root, "project.godot", "config_version=5\n\n[application]\n\nconfig/name=\"Fixture\"\n")
	writeCLIFile(t, root, "export_presets.cfg", presets)
	writeCLIFile(t, root, exportKit+"/Versions/A/"+exportABIFile, "{\"sample\":\"compiler metadata\"}\n")
	writeCLIFile(t, root, "content/runtime.json", "{\"items\": []}\n")
	writeCLIFile(t, root, ".gdkitignore", "addons/\n")
	kit := filepath.Join(root, filepath.FromSlash(exportKit))
	require.NoError(t, os.Symlink("A", filepath.Join(kit, "Versions", "Current")))
	require.NoError(t, os.Symlink(filepath.Join("Versions", "Current", "Modules"), filepath.Join(kit, "Modules")))
	return root
}

func TestRunProjectCheckTextIsStable(t *testing.T) {
	root := exportProject(t, "")
	var stdout, stderr bytes.Buffer
	code := run([]string{"project", "check", root}, &stdout, &stderr)
	require.Equal(t, 0, code, stderr.String())
	assert.Empty(t, stderr.String())
	assert.Equal(t, "Linux  warning  export.swift-abi-metadata\n"+
		"3 Swift ABI files could add 93 bytes to this pack.\n"+
		"Example  "+exportKit+"/"+exportABIFile+"\n"+
		"Consider adding "+exportABIExclusion+" to exclude_filter.\n"+
		"\n"+
		"Linux: 4 candidate files, 107 selected source bytes (an estimate, not the pack size)\n"+
		"project check: 1 findings across 1 checked presets\n", stdout.String())

	var implicit bytes.Buffer
	require.Equal(t, 0, run([]string{"project", root}, &implicit, &stderr))
	assert.Equal(t, stdout.String(), implicit.String())
}

func TestRunProjectCheckPassesWhenTheMetadataIsExcluded(t *testing.T) {
	root := exportProject(t, exportPreset("0", "Linux", "Linux", "all_resources", "", exportABIExclusion))
	var stdout, stderr bytes.Buffer
	code := run([]string{"project", "check", root}, &stdout, &stderr)
	require.Equal(t, 0, code, stderr.String())
	assert.Equal(t, "Linux: 1 candidate files, 14 selected source bytes (an estimate, not the pack size)\n"+
		"project check passed (1 presets checked)\n", stdout.String())
}

func TestRunProjectCheckJSONIsStableAndPromotionFailsTheRun(t *testing.T) {
	root := exportProject(t, exportPreset("0", "Linux", "Linux", "all_resources", "", "")+
		exportPreset("1", "Android", "Android", "all_resources", "", exportABIExclusion))
	writeCLIFile(t, root, ".ci/project.json", `{
  "version": 1,
  "required_paths": ["addons/Example/Example.framework"],
  "severity": {"export.swift-abi-metadata": "error", "export.duplicate-resources": "warning"},
  "presets": {"Linux": {"max_total_bytes": 106}}
}`)
	var stdout, stderr bytes.Buffer
	code := run([]string{"project", "check", "--config", ".ci/project.json", "--format", "json", root}, &stdout, &stderr)
	require.Equal(t, 1, code, stderr.String())
	assert.Empty(t, stderr.String())

	var report projectcheck.Report
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &report))
	assert.Equal(t, []projectcheck.CheckedPreset{
		{Name: "Linux", Platform: "Linux", CandidateCount: 4, SourceBytes: 107},
		{Name: "Android", Platform: "Android", CandidateCount: 1, SourceBytes: 14},
	}, report.CheckedPresets)
	require.Len(t, report.Diagnostics, 3)
	assert.Equal(t, projectcheck.RuleDuplicateResources, report.Diagnostics[0].Rule)
	assert.Equal(t, int64(62), *report.Diagnostics[0].RedundantBytes)
	assert.Equal(t, projectcheck.RuleSizeBudget, report.Diagnostics[1].Rule)
	assert.Equal(t, int64(1), *report.Diagnostics[1].ExcessBytes)
	assert.Equal(t, projectcheck.SeverityError, report.Diagnostics[2].Severity)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &raw))
	assert.Equal(t, []any{}, raw["skipped_presets"])
	budget := raw["diagnostics"].([]any)[1].(map[string]any)
	assert.Equal(t, []any{}, budget["paths"])
	assert.NotContains(t, budget, "redundant_bytes")
	assert.NotContains(t, stdout.String(), "compiler metadata", "file contents are never printed")
	assert.NotContains(t, stdout.String(), "Fixture", "project settings are never printed")

	var again bytes.Buffer
	run([]string{"project", "check", "--config", ".ci/project.json", "--format", "json", root}, &again, &stderr)
	assert.Equal(t, stdout.String(), again.String())

	var disabled bytes.Buffer
	code = run([]string{"project", "check", "--config", ".ci/project.json", "--format", "json",
		"--disable", "export.swift-abi-metadata, export.duplicate-resources", root}, &disabled, &stderr)
	require.Equal(t, 0, code, stderr.String())
	require.NoError(t, json.Unmarshal(disabled.Bytes(), &report))
	require.Len(t, report.Diagnostics, 1)
	assert.Equal(t, projectcheck.RuleSizeBudget, report.Diagnostics[0].Rule)
	assert.Equal(t, int64(107), report.CheckedPresets[0].SourceBytes)
}

func TestRunProjectCheckSelectsOnePreset(t *testing.T) {
	root := exportProject(t, exportPreset("0", "Linux", "Linux", "all_resources", "", "")+
		exportPreset("1", "Scenes", "Linux", "scenes", "", ""))
	var stdout, stderr bytes.Buffer
	code := run([]string{"project", "check", "--preset", "Linux", root}, &stdout, &stderr)
	require.Equal(t, 0, code, stderr.String())
	assert.Contains(t, stdout.String(), "Scenes: skipped, not selected by --preset\n")
	assert.Contains(t, stdout.String(), "Linux: 4 candidate files, 107 selected source bytes")
}

func TestRunProjectCheckFailuresExitTwoWithAnEnvelopeAndNoReport(t *testing.T) {
	unfiltered := exportPreset("0", "Linux", "Linux", "all_resources", "", "")
	tests := []struct {
		name    string
		presets string
		policy  string
		arrange func(t *testing.T, root string)
		args    []string
		kind    string
		message string
	}{
		{name: "unsupported mode", presets: unfiltered + exportPreset("1", "Scenes", "Linux", "scenes", "", ""),
			kind: failure.AnalysisFailed, message: `cannot assess "Scenes" (export_filter "scenes")`},
		{name: "unknown preset", args: []string{"--preset", "linux"}, kind: failure.UsageArguments, message: `--preset "linux" names no preset`},
		{name: "unknown rule", args: []string{"--disable", "export.nope"}, kind: failure.UsageArguments, message: `--disable names unknown rule "export.nope"`},
		{name: "two roots", args: []string{"extra"}, kind: failure.UsageArguments, message: "at most one project root"},
		{name: "explicit config absent", args: []string{"--config", "ci/absent.json"}, kind: failure.ConfigRead, message: "read project config"},
		{name: "invalid policy", policy: `{"version": 1, "severity": {"export.size-budget": "fatal"}}`, kind: failure.ConfigInvalid, message: `unknown severity "fatal"`},
		{name: "unknown policy key", policy: `{"version": 1, "globs": []}`, kind: failure.ConfigUnknownKey, message: `unknown key "globs"`},
		{name: "stale policy preset", policy: `{"version": 1, "presets": {"Renamed": {}}}`, kind: failure.ConfigInvalid, message: `names preset "Renamed"`},
		{name: "missing required path", policy: `{"version": 1, "required_paths": ["addons/Absent"]}`, kind: failure.ProjectLoad, message: "required path addons/Absent is missing"},
		{name: "version floor", args: []string{"--minimum-version", "999.0.0"}, kind: failure.UsageVersionFloor, message: "--minimum-version 999.0.0"},
		{name: "missing presets", arrange: func(t *testing.T, root string) {
			require.NoError(t, os.Remove(filepath.Join(root, "export_presets.cfg")))
		}, kind: failure.ProjectLoad, message: "read export_presets.cfg"},
		{name: "missing manifest", arrange: func(t *testing.T, root string) {
			require.NoError(t, os.Remove(filepath.Join(root, "project.godot")))
		}, kind: failure.ProjectLoad, message: "read project.godot"},
		{name: "broken link", arrange: func(t *testing.T, root string) {
			require.NoError(t, os.Symlink("absent", filepath.Join(root, "content", "dangling")))
		}, kind: failure.ProjectLoad, message: "resolve symlink content/dangling"},
		{name: "directory cycle", arrange: func(t *testing.T, root string) {
			require.NoError(t, os.Symlink("..", filepath.Join(root, "content", "up")))
		}, kind: failure.ProjectLoad, message: "closes a directory cycle"},
		{name: "duplicate preset key", presets: "[preset.0]\nname=\"Linux\"\nname=\"Other\"\nexport_filter=\"all_resources\"\n",
			kind: failure.ProjectLoad, message: `key "name" is assigned more than once`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := exportProject(t, test.presets)
			if test.policy != "" {
				writeCLIFile(t, root, ".gdkit/project.json", test.policy)
			}
			if test.arrange != nil {
				test.arrange(t, root)
			}
			before := exportTreeListing(t, root)
			args := append([]string{"project", "check", "--format", "json"}, test.args...)
			var stdout, stderr bytes.Buffer
			code := run(append(args, root), &stdout, &stderr)
			require.Equal(t, 2, code, stderr.String())
			assert.Empty(t, stdout.String(), "a failed assessment publishes no report")
			var envelope failureEnvelope
			require.NoError(t, json.Unmarshal(stderr.Bytes(), &envelope), stderr.String())
			assert.Equal(t, test.kind, envelope.Error.Kind)
			assert.Contains(t, envelope.Error.Message, test.message)
			assert.Equal(t, before, exportTreeListing(t, root))

			var text bytes.Buffer
			stdout.Reset()
			code = run(append(append([]string{"project", "check"}, test.args...), root), &stdout, &text)
			require.Equal(t, 2, code)
			assert.Empty(t, stdout.String())
			assert.True(t, strings.HasPrefix(text.String(), "gdkit: "), text.String())
		})
	}
}

// A failed assessment outranks findings: the run that would have exited 1
// exits 2 once anything about it cannot be trusted.
func TestRunProjectCheckFailureTakesPrecedenceOverFindings(t *testing.T) {
	root := exportProject(t, "")
	writeCLIFile(t, root, ".gdkit/project.json",
		`{"version": 1, "severity": {"export.swift-abi-metadata": "error"}, "required_paths": ["addons/Absent"]}`)
	var stdout, stderr bytes.Buffer
	require.Equal(t, 2, run([]string{"project", "check", root}, &stdout, &stderr))
	assert.Empty(t, stdout.String())
}

func TestRunProjectCheckRejectsBadFlagsAsText(t *testing.T) {
	root := exportProject(t, "")
	var stdout, stderr bytes.Buffer
	require.Equal(t, 2, run([]string{"project", "check", "--format", "yaml", root}, &stdout, &stderr))
	assert.Contains(t, stderr.String(), `gdkit: unknown output format "yaml"`)

	stderr.Reset()
	require.Equal(t, 2, run([]string{"project", "check", "--preset", "Linux", "--preset", "Android", root}, &stdout, &stderr))
	assert.Contains(t, stderr.String(), "--preset may be given only once")
	assert.Empty(t, stdout.String())
}

func TestUsageListsProjectCheck(t *testing.T) {
	var stdout, stderr bytes.Buffer
	require.Equal(t, 0, run([]string{"help"}, &stdout, &stderr))
	assert.Contains(t, stdout.String(), "project check")
}

// exportTreeListing names every entry under root with its size, mode, and
// modification time, which is enough to show a run wrote nothing.
func exportTreeListing(t *testing.T, root string) []string {
	t.Helper()
	var listing []string
	require.NoError(t, filepath.WalkDir(root, func(name string, entry os.DirEntry, err error) error {
		require.NoError(t, err)
		info, err := entry.Info()
		require.NoError(t, err)
		relative, err := filepath.Rel(root, name)
		require.NoError(t, err)
		listing = append(listing, relative+" "+info.Mode().String()+" "+info.ModTime().String()+" "+
			strings.Repeat("#", int(info.Size()%7)))
		return nil
	}))
	sort.Strings(listing)
	return listing
}

// packLister prints every file a pack holds. It runs from an empty project, so
// a path it prints came out of the pack and not from loose files beside it.
const packLister = `extends SceneTree


func _init() -> void:
	if not ProjectSettings.load_resource_pack(OS.get_environment("GDKIT_PACK")):
		print("PACK_FAILED")
		quit(1)
		return
	_walk("res://")
	print("PACK_LISTED")
	quit()


func _walk(path: String) -> void:
	var directory := DirAccess.open(path)
	if directory == null:
		return
	for name in directory.get_files():
		print("ENTRY ", path.path_join(name))
	for name in directory.get_directories():
		_walk(path.path_join(name))
`

// TestProjectCheckGodotExport holds the export model against a real export: it
// exports the fixture with Godot, lists the pack from an empty project, and
// requires the JSON resources gdkit selects to be exactly the ones Godot
// packed, before and after the suggested exclusion and through filters that
// exercise case, prefixes, whitespace, and include/exclude precedence.
func TestProjectCheckGodotExport(t *testing.T) {
	godot := strings.TrimSpace(os.Getenv("GODOT_BIN"))
	if godot == "" {
		t.Skip("GODOT_BIN is required for the Godot 4.7.2 export oracle")
	}
	version, err := exec.Command(godot, "--version").CombinedOutput()
	require.NoError(t, err, "Godot version probe failed")
	require.True(t, strings.HasPrefix(strings.TrimSpace(string(version)), "4.7.2"), string(version))

	viewer := t.TempDir()
	writeCLIFile(t, viewer, "project.godot", "config_version=5\n")
	writeCLIFile(t, viewer, "list.gd", packLister)

	packed := func(t *testing.T, root, preset string) []string {
		t.Helper()
		pack := filepath.Join(t.TempDir(), "export.pck")
		export := exec.Command(godot, "--headless", "--path", root, "--export-pack", preset, pack)
		// The headless editor's exit status is not evidence either way: it can
		// fail during teardown after writing a complete pack. The pack itself
		// is the evidence, and the listing below proves it loads.
		output, _ := export.CombinedOutput()
		require.FileExists(t, pack, string(output))
		list := exec.Command(godot, "--headless", "--path", viewer, "--script", "list.gd")
		list.Env = append(os.Environ(), "GDKIT_PACK="+pack)
		output, _ = list.CombinedOutput()
		require.NotContains(t, string(output), "PACK_FAILED")
		require.Contains(t, string(output), "PACK_LISTED")
		var entries []string
		for _, line := range strings.Split(string(output), "\n") {
			entry, ok := strings.CutPrefix(strings.TrimSpace(line), "ENTRY res://")
			// The viewer's own two files and Godot's generated project data
			// are in every listing and are not project resources.
			if !ok || entry == "list.gd" || strings.HasPrefix(entry, "project.") || strings.HasPrefix(entry, ".godot/") {
				continue
			}
			entries = append(entries, entry)
		}
		sort.Strings(entries)
		return entries
	}
	selected := func(t *testing.T, root, preset string) ([]string, projectcheck.Report) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		writeCLIFile(t, root, ".gdkit/project.json", `{"version": 1, "presets": {"`+preset+`": {"development_globs": ["*"]}}}`)
		code := run([]string{"project", "check", "--format", "json", "--preset", preset, root}, &stdout, &stderr)
		require.Equal(t, 0, code, stderr.String())
		var report projectcheck.Report
		require.NoError(t, json.Unmarshal(stdout.Bytes(), &report))
		// The catch-all development glob lists the preset's whole selection.
		for _, diagnostic := range report.Diagnostics {
			if diagnostic.Rule == projectcheck.RuleDevelopmentFiles {
				return diagnostic.Paths, report
			}
		}
		return nil, report
	}

	abiPaths := []string{
		exportKit + "/" + exportABIFile,
		exportKit + "/Versions/A/" + exportABIFile,
		exportKit + "/Versions/Current/" + exportABIFile,
	}
	tests := []struct {
		name    string
		include string
		exclude string
		want    []string
	}{
		{name: "unfiltered", want: append([]string{"content/runtime.json"}, abiPaths...)},
		{name: "suggested exclusion", exclude: exportABIExclusion, want: []string{"content/runtime.json"}},
		{name: "mixed case with prefix and whitespace", exclude: "  RES://ADDONS/**/modules/*.SwiftModule/*.ABI.json , ",
			want: []string{"content/runtime.json"}},
		{name: "exclude wins over include", include: "ignored/*, notes/*.txt, content/*", exclude: "notes/draft.???,content/runtime.????",
			want: append([]string{"notes/kept.txt"}, abiPaths...)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := exportProject(t, exportPreset("0", "Linux", "Linux", "all_resources", test.include, test.exclude)+
				exportPreset("1", "Android", "Android", "all_resources", "", ""))
			writeCLIFile(t, root, "ignored/.gdignore", "")
			writeCLIFile(t, root, "ignored/data.json", "{\"ignored\": true}\n")
			writeCLIFile(t, root, "notes/kept.txt", "kept\n")
			writeCLIFile(t, root, "notes/draft.txt", "draft\n")
			// Importing first is what a developer's checkout looks like; its
			// exit status is as unreliable as the export's, and the export
			// scans the filesystem again regardless.
			_ = exec.Command(godot, "--headless", "--path", root, "--import").Run()

			sort.Strings(test.want)
			paths, report := selected(t, root, "Linux")
			assert.Equal(t, test.want, packed(t, root, "Linux"), "what Godot packed")
			assert.Equal(t, test.want, paths, "what gdkit selected")

			swift := 0
			for _, diagnostic := range report.Diagnostics {
				if diagnostic.Rule == projectcheck.RuleSwiftABIMetadata {
					swift = diagnostic.Count
				}
			}
			packedABI := 0
			for _, entry := range test.want {
				if strings.HasSuffix(entry, ".abi.json") {
					packedABI++
				}
			}
			assert.Equal(t, packedABI, swift)
		})
	}
}
