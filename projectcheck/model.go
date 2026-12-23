// Package projectcheck is the export audit behind gdkit project check: for
// each export preset it models which files Godot would put in the pack and
// reports the ones that deserve a second look before a release build is paid
// for.
//
// It is read-only and it is an estimate. Sizes are the bytes of the selected
// source files, not of a compressed pack or of imported artifacts, and the
// resource model is a bounded list of extensions. A real export remains the
// authority; this is the check that runs in seconds after installing addons.
package projectcheck

// Severity is how a finding affects the exit status.
type Severity string

const (
	// SeverityOff turns a rule off; it never appears on a finding.
	SeverityOff     Severity = "off"
	SeverityWarning Severity = "warning"
	SeverityError   Severity = "error"
)

// Rule names are a public contract: they appear in JSON output, in the policy
// file, and in --disable.
const (
	RuleSwiftABIMetadata   = "export.swift-abi-metadata"
	RuleDuplicateResources = "export.duplicate-resources"
	RuleDevelopmentFiles   = "export.development-files"
	RuleSizeBudget         = "export.size-budget"
)

// Rule is one registry entry. The registry is the single place a rule's name,
// default severity, and description live, so validation, defaults, and help
// cannot drift apart.
type Rule struct {
	Name    string
	Default Severity
	Summary string
}

var registry = []Rule{
	{RuleDevelopmentFiles, SeverityWarning, "a selected file matches one of the preset's development_globs"},
	// Off until a project asks: identical bytes at two paths is how every
	// framework with a Versions/Current link looks, and whether that is waste
	// depends on whether anything loads the second path.
	{RuleDuplicateResources, SeverityOff, "two or more selected files hold identical bytes"},
	{RuleSizeBudget, SeverityWarning, "a selected file or the preset total exceeds its configured byte limit"},
	{RuleSwiftABIMetadata, SeverityWarning, "Swift compiler ABI metadata is selected for the pack"},
}

// Rules returns the registry, sorted by name.
func Rules() []Rule {
	rules := make([]Rule, len(registry))
	copy(rules, registry)
	return rules
}

// IsRule reports whether name is a rule this package reports.
func IsRule(name string) bool {
	for _, rule := range registry {
		if rule.Name == name {
			return true
		}
	}
	return false
}

// Report is one complete audit. It is only ever returned whole: a failure
// anywhere yields an error and no report.
type Report struct {
	CheckedPresets []CheckedPreset `json:"checked_presets"`
	SkippedPresets []SkippedPreset `json:"skipped_presets"`
	Diagnostics    []Diagnostic    `json:"diagnostics"`
}

// CheckedPreset is one audited preset's selection. The totals describe the
// selection itself and do not depend on which rules are enabled.
type CheckedPreset struct {
	Name     string `json:"name"`
	Platform string `json:"platform"`
	// CandidateCount is how many distinct logical paths the preset selects.
	CandidateCount int `json:"candidate_count"`
	// SourceBytes is the sum of their source sizes: an estimate of what is
	// selected, not the size of the pack.
	SourceBytes int64 `json:"source_bytes"`
}

// SkippedPreset is a preset the run did not audit, and why.
type SkippedPreset struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// ReasonNotSelected is the reason given for a preset --preset left out.
const ReasonNotSelected = "not selected by --preset"

// Diagnostic is one finding about one preset.
type Diagnostic struct {
	Preset   string   `json:"preset"`
	Rule     string   `json:"rule"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
	// Paths is sorted and project-relative. A finding about a preset's total
	// names no path.
	Paths []string `json:"paths"`
	Count int      `json:"count"`
	// SourceBytes is the source size of what the finding is about.
	SourceBytes    int64  `json:"source_bytes"`
	Suggestion     string `json:"suggestion,omitempty"`
	RedundantBytes *int64 `json:"redundant_bytes,omitempty"`
	LimitBytes     *int64 `json:"limit_bytes,omitempty"`
	ExcessBytes    *int64 `json:"excess_bytes,omitempty"`
}

// Failed reports whether any finding is an error.
func (r Report) Failed() bool {
	for _, diagnostic := range r.Diagnostics {
		if diagnostic.Severity == SeverityError {
			return true
		}
	}
	return false
}
