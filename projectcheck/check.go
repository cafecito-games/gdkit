package projectcheck

import (
	"crypto/sha256"
	"fmt"
	"math"
	"path"
	"sort"
	"strings"

	"github.com/cafecito-games/gdkit/internal/failure"
	"github.com/cafecito-games/gdkit/project"
)

// exportOnlyExtensions are the extensions the export model adds to the shared
// standard resource list. They are spelled out here rather than folded into
// that list because the asset checker deliberately leaves .json out of what it
// reports, while Godot's editor recognizes every .json file as a resource and
// packs it — which is the whole reason this audit exists.
var exportOnlyExtensions = []string{".json", ".gdextension"}

// nativeIconFilters are the two patterns Godot's exporter adds to every
// preset's include list before the preset's own.
var nativeIconFilters = compileFilters("*.icns,*.ico")

// importSidecarFilter removes what the exporter removes last: .import
// sidecars, which it packs separately from the resources they describe.
var importSidecarFilter = compileFilters("*.import")

// Checker audits a project's export presets against one policy.
type Checker struct {
	compiled   *compiledConfig
	extensions map[string]struct{}
}

// NewChecker validates the policy and compiles it.
func NewChecker(config Config) (*Checker, error) {
	compiled, err := config.validate()
	if err != nil {
		return nil, failure.Wrap(failure.ConfigInvalid, err)
	}
	extensions := make(map[string]struct{})
	for _, extension := range project.StandardResourceExtensions() {
		extensions[extension] = struct{}{}
	}
	for _, extension := range exportOnlyExtensions {
		extensions[extension] = struct{}{}
	}
	return &Checker{compiled: compiled, extensions: extensions}, nil
}

// ModeledExtensions returns the sorted extensions the resource model treats as
// packed without an include filter.
func (c *Checker) ModeledExtensions() []string {
	extensions := make([]string, 0, len(c.extensions)+2)
	for extension := range c.extensions {
		extensions = append(extensions, extension)
	}
	extensions = append(extensions, ".icns", ".ico")
	sort.Strings(extensions)
	return extensions
}

// Options narrows one run.
type Options struct {
	// Preset is the exact, case-sensitive name of the one preset to audit, or
	// empty for every preset.
	Preset string
	// Disable names rules to turn off for this run. It is applied after the
	// policy's severities and affects nothing but those rules: every input is
	// still validated.
	Disable []string
}

// Check audits the inventory. It returns a complete report or an error, never
// part of one, and it writes nothing.
func (c *Checker) Check(inventory *project.ExportInventory, options Options) (Report, error) {
	if err := checkManifest(inventory.Manifest); err != nil {
		return Report{}, err
	}
	presets, err := parsePresets(inventory.Presets)
	if err != nil {
		return Report{}, err
	}
	severity := make(map[string]Severity, len(c.compiled.severity))
	for rule, value := range c.compiled.severity {
		severity[rule] = value
	}
	for _, rule := range options.Disable {
		if !IsRule(rule) {
			return Report{}, failure.Wrap(failure.UsageArguments, fmt.Errorf("unknown rule %q", rule))
		}
		severity[rule] = SeverityOff
	}
	known := make(map[string]struct{}, len(presets))
	for _, current := range presets {
		known[current.name] = struct{}{}
	}
	for _, name := range sortedKeys(c.compiled.presets) {
		if _, ok := known[name]; !ok {
			return Report{}, failure.WrapKey(failure.ConfigInvalid, "", "presets."+name,
				fmt.Errorf("project config names preset %q, which %s does not declare", name, project.PresetsFileName))
		}
	}
	if options.Preset != "" {
		if _, ok := known[options.Preset]; !ok {
			return Report{}, failure.Wrap(failure.UsageArguments,
				fmt.Errorf("--preset %q names no preset in %s (names are case-sensitive)", options.Preset, project.PresetsFileName))
		}
	}
	report := Report{CheckedPresets: []CheckedPreset{}, SkippedPresets: []SkippedPreset{}, Diagnostics: []Diagnostic{}}
	var selected []preset
	var unsupported []string
	for _, current := range presets {
		if options.Preset != "" && current.name != options.Preset {
			report.SkippedPresets = append(report.SkippedPresets, SkippedPreset{Name: current.name, Reason: ReasonNotSelected})
			continue
		}
		if current.mode != exportAllResources {
			unsupported = append(unsupported, fmt.Sprintf("%q (export_filter %q)", current.name, current.mode))
			continue
		}
		selected = append(selected, current)
	}
	if len(unsupported) > 0 {
		// A preset this model cannot assess is never reported as clean, and
		// neither is the run that contained it.
		return Report{}, failure.WrapPath(failure.AnalysisFailed, project.PresetsFileName,
			fmt.Errorf("cannot assess %s: only export_filter %q is supported; select a supported preset with --preset",
				strings.Join(unsupported, ", "), exportAllResources))
	}
	for _, required := range c.compiled.required {
		if !inventory.HasFile(required) && !inventory.HasDirectory(required) {
			return Report{}, failure.WrapKey(failure.ProjectLoad, required, "required_paths",
				fmt.Errorf("required path %s is missing from the project tree Godot scans; install the project's dependencies before auditing", required))
		}
	}
	digests := &digestCache{inventory: inventory, known: make(map[string][sha256.Size]byte)}
	var selections [][]project.ExportFile
	for _, current := range selected {
		files := c.selectFiles(inventory, current)
		selections = append(selections, files)
		total, err := totalBytes(current.name, files)
		if err != nil {
			return Report{}, err
		}
		report.CheckedPresets = append(report.CheckedPresets, CheckedPreset{
			Name: current.name, Platform: current.platform, CandidateCount: len(files), SourceBytes: total,
		})
		run := presetRun{name: current.name, files: files, total: total, policy: c.compiled.presets[current.name]}
		findings, err := run.diagnostics(severity, digests)
		if err != nil {
			return Report{}, err
		}
		report.Diagnostics = append(report.Diagnostics, findings...)
	}
	// Nothing is published about a file that cannot be read or is no longer
	// the one that was measured. This runs after every rule so it also covers
	// the time the rules took, and before the mounts are re-verified because
	// it reads through them by logical path.
	verified := make(map[string]struct{})
	for _, files := range selections {
		for _, file := range files {
			if _, done := verified[file.Path]; done {
				continue
			}
			verified[file.Path] = struct{}{}
			if err := inventory.VerifyFile(file.Path); err != nil {
				return Report{}, failure.WrapPath(failure.ProjectLoad, file.Path, err)
			}
		}
	}
	if err := inventory.Verify(); err != nil {
		return Report{}, failure.Wrap(failure.ProjectLoad, err)
	}
	sort.SliceStable(report.Diagnostics, func(i, j int) bool {
		left, right := report.Diagnostics[i], report.Diagnostics[j]
		if left.Preset != right.Preset {
			return left.Preset < right.Preset
		}
		if left.Rule != right.Rule {
			return left.Rule < right.Rule
		}
		// A finding about a preset's total names no path and sorts ahead of
		// the per-file findings of the same rule.
		return firstPath(left) < firstPath(right)
	})
	return report, nil
}

func firstPath(diagnostic Diagnostic) string {
	if len(diagnostic.Paths) == 0 {
		return ""
	}
	return diagnostic.Paths[0]
}

// selectFiles builds the one selected path set every rule and both renderers
// read. It follows the exporter's own order: the scanned resources, then the
// native icon patterns, then include_filter, then exclude_filter, then the
// removal of .import sidecars. The inventory holds each logical path once, so
// a path several patterns match is still counted once.
func (c *Checker) selectFiles(inventory *project.ExportInventory, current preset) []project.ExportFile {
	var files []project.ExportFile
	for _, file := range inventory.Files {
		chosen := c.scannedResource(file.Path) || nativeIconFilters.matches(file.Path) || current.include.matches(file.Path)
		if !chosen || current.exclude.matches(file.Path) || importSidecarFilter.matches(file.Path) {
			continue
		}
		files = append(files, file)
	}
	return files
}

// scannedResource reports whether the editor's filesystem scan lists the file
// as a resource. The scan passes over hidden files, which is why a hidden file
// can still be packed by an include filter but never by its extension alone.
func (c *Checker) scannedResource(logical string) bool {
	base := path.Base(logical)
	if strings.HasPrefix(base, ".") {
		return false
	}
	_, ok := c.extensions[strings.ToLower(path.Ext(base))]
	return ok
}

func totalBytes(presetName string, files []project.ExportFile) (int64, error) {
	var total int64
	for _, file := range files {
		if file.Size < 0 || file.Size > math.MaxInt64-total {
			return 0, failure.WrapPath(failure.AnalysisFailed, file.Path,
				fmt.Errorf("preset %q: source byte total overflows at %s", presetName, file.Path))
		}
		total += file.Size
	}
	return total, nil
}

// digestCache reads each file's content at most once per run, however many
// presets select it.
type digestCache struct {
	inventory *project.ExportInventory
	known     map[string][sha256.Size]byte
}

func (d *digestCache) digest(logical string) ([sha256.Size]byte, error) {
	if digest, ok := d.known[logical]; ok {
		return digest, nil
	}
	digest, err := d.inventory.ContentDigest(logical)
	if err != nil {
		return digest, failure.WrapPath(failure.ProjectLoad, logical, err)
	}
	d.known[logical] = digest
	return digest, nil
}

// presetRun is one preset's selection and policy, which is everything a rule
// may read.
type presetRun struct {
	name   string
	files  []project.ExportFile
	total  int64
	policy compiledPreset
}

func (r presetRun) diagnostics(severity map[string]Severity, digests *digestCache) ([]Diagnostic, error) {
	var findings []Diagnostic
	add := func(rule string, produced ...Diagnostic) {
		for _, diagnostic := range produced {
			diagnostic.Preset, diagnostic.Rule, diagnostic.Severity = r.name, rule, severity[rule]
			findings = append(findings, diagnostic)
		}
	}
	if severity[RuleSwiftABIMetadata] != SeverityOff {
		add(RuleSwiftABIMetadata, r.swiftABIMetadata()...)
	}
	if severity[RuleDuplicateResources] != SeverityOff {
		duplicates, err := r.duplicateResources(digests)
		if err != nil {
			return nil, err
		}
		add(RuleDuplicateResources, duplicates...)
	}
	if severity[RuleDevelopmentFiles] != SeverityOff {
		add(RuleDevelopmentFiles, r.developmentFiles()...)
	}
	if severity[RuleSizeBudget] != SeverityOff {
		add(RuleSizeBudget, r.sizeBudget()...)
	}
	return findings, nil
}

// swiftABIPath reports whether the path is Modules/<name>.swiftmodule/<file>.abi.json
// by its last three components. It reads components and never contents: a JSON
// file that merely mentions such a path is data, and a file that merely ends
// in .abi.json somewhere else is not compiler output.
func swiftABIPath(logical string) bool {
	components := strings.Split(logical, "/")
	if len(components) < 3 {
		return false
	}
	file, module, modules := components[len(components)-1], components[len(components)-2], components[len(components)-3]
	return modules == "Modules" &&
		strings.HasSuffix(module, ".swiftmodule") && module != ".swiftmodule" &&
		strings.HasSuffix(file, ".abi.json") && file != ".abi.json"
}

// swiftABIExclusions are the exclusions that may be suggested, narrowest
// first. One is offered only when it removes exactly the reported files.
var swiftABIExclusions = []string{
	"addons/**/Modules/*.swiftmodule/*.abi.json",
	"**/Modules/*.swiftmodule/*.abi.json",
}

func (r presetRun) swiftABIMetadata() []Diagnostic {
	var paths []string
	var size int64
	for _, file := range r.files {
		if swiftABIPath(file.Path) {
			paths = append(paths, file.Path)
			size += file.Size
		}
	}
	if len(paths) == 0 {
		return nil
	}
	diagnostic := Diagnostic{
		Message: fmt.Sprintf("%s could add %s to this pack.",
			plural(len(paths), "Swift ABI file", "Swift ABI files"), byteCount(size)),
		Paths: paths, Count: len(paths), SourceBytes: size,
	}
	for _, exclusion := range swiftABIExclusions {
		if r.removesExactly(compileFilters(exclusion), paths) {
			diagnostic.Suggestion = fmt.Sprintf("Consider adding %s to exclude_filter.", exclusion)
			break
		}
	}
	return []Diagnostic{diagnostic}
}

// removesExactly reports whether the exclusion would remove the given sorted
// selected paths and nothing else the preset selects. Because "*" crosses a
// slash in a Godot filter, a pattern that looks narrow can reach further than
// it reads; a suggestion that also removed a file the game loads would be
// worse than none.
func (r presetRun) removesExactly(exclusion filters, paths []string) bool {
	matched := 0
	for _, file := range r.files {
		if !exclusion.matches(file.Path) {
			continue
		}
		if matched >= len(paths) || paths[matched] != file.Path {
			return false
		}
		matched++
	}
	return matched == len(paths)
}

func (r presetRun) duplicateResources(digests *digestCache) ([]Diagnostic, error) {
	// Size is free and content is not, so only files that share a nonzero
	// size with another are ever read.
	bySize := make(map[int64][]project.ExportFile)
	for _, file := range r.files {
		if file.Size > 0 {
			bySize[file.Size] = append(bySize[file.Size], file)
		}
	}
	type contentKey struct {
		size   int64
		digest [sha256.Size]byte
	}
	groups := make(map[contentKey][]string)
	for size, files := range bySize {
		if len(files) < 2 {
			continue
		}
		for _, file := range files {
			digest, err := digests.digest(file.Path)
			if err != nil {
				return nil, err
			}
			key := contentKey{size: size, digest: digest}
			groups[key] = append(groups[key], file.Path)
		}
	}
	var findings []Diagnostic
	for key, paths := range groups {
		if len(paths) < 2 {
			continue
		}
		sort.Strings(paths)
		count := int64(len(paths))
		if key.size > math.MaxInt64/count {
			return nil, failure.WrapPath(failure.AnalysisFailed, paths[0],
				fmt.Errorf("preset %q: duplicate byte total overflows at %s", r.name, paths[0]))
		}
		total := key.size * count
		redundant := total - key.size
		findings = append(findings, Diagnostic{
			Message: fmt.Sprintf("%d files hold identical bytes: %s selected, %s potentially redundant.",
				len(paths), byteCount(total), byteCount(redundant)),
			Paths: paths, Count: len(paths), SourceBytes: total, RedundantBytes: &redundant,
			Suggestion: "Consider excluding all but one copy with exclude_filter once nothing loads the others.",
		})
	}
	return findings, nil
}

func (r presetRun) developmentFiles() []Diagnostic {
	if len(r.policy.development) == 0 {
		return nil
	}
	var paths []string
	var size int64
	used := make(map[int]struct{})
	for _, file := range r.files {
		if index := r.policy.development.first(file.Path); index >= 0 {
			paths = append(paths, file.Path)
			size += file.Size
			used[index] = struct{}{}
		}
	}
	if len(paths) == 0 {
		return nil
	}
	var globs []string
	for index, glob := range r.policy.developmentGlobs {
		if _, ok := used[index]; ok {
			globs = append(globs, glob)
		}
	}
	return []Diagnostic{{
		Message: fmt.Sprintf("%s could add %s to this pack.",
			plural(len(paths), "development file", "development files"), byteCount(size)),
		Paths: paths, Count: len(paths), SourceBytes: size,
		Suggestion: fmt.Sprintf("Consider adding %s to exclude_filter.", strings.Join(globs, ",")),
	}}
}

func (r presetRun) sizeBudget() []Diagnostic {
	var findings []Diagnostic
	if limit := r.policy.maxTotalBytes; limit != nil && r.total > *limit {
		excess := r.total - *limit
		findings = append(findings, Diagnostic{
			Message: fmt.Sprintf("The preset selects %s, %s over its total limit of %s.",
				byteCount(r.total), byteCount(excess), byteCount(*limit)),
			Paths: []string{}, Count: len(r.files), SourceBytes: r.total,
			LimitBytes: limit, ExcessBytes: &excess,
			Suggestion: "Exclude files with exclude_filter or raise max_total_bytes.",
		})
	}
	if limit := r.policy.maxFileBytes; limit != nil {
		for _, file := range r.files {
			if file.Size <= *limit {
				continue
			}
			excess := file.Size - *limit
			findings = append(findings, Diagnostic{
				Message: fmt.Sprintf("One file is %s, %s over the file limit of %s.",
					byteCount(file.Size), byteCount(excess), byteCount(*limit)),
				Paths: []string{file.Path}, Count: 1, SourceBytes: file.Size,
				LimitBytes: limit, ExcessBytes: &excess,
				Suggestion: "Shrink or exclude the file, or raise max_file_bytes.",
			})
		}
	}
	return findings
}

func plural(count int, one, many string) string {
	if count == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", count, many)
}

func byteCount(size int64) string {
	if size == 1 {
		return "1 byte"
	}
	return fmt.Sprintf("%d bytes", size)
}
