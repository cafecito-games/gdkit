package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/cafecito-games/gdkit/internal/failure"
	"github.com/cafecito-games/gdkit/project"
	"github.com/cafecito-games/gdkit/projectcheck"
)

func runProject(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runProjectCheck(nil, stdout, stderr)
	}
	switch args[0] {
	case "check":
		return runProjectCheck(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usageText)
		return 0
	default:
		// "gdkit project ." and "gdkit project --format json" both mean check.
		return runProjectCheck(args, stdout, stderr)
	}
}

// singleValue is a string flag that may be given once. flag.String keeps the
// last of several, which for --preset would audit one preset while the caller
// believes it named two.
type singleValue struct {
	name  string
	value string
	set   bool
}

func (s *singleValue) String() string { return s.value }

func (s *singleValue) Set(value string) error {
	if s.set {
		return fmt.Errorf("--%s may be given only once", s.name)
	}
	if value == "" {
		return fmt.Errorf("--%s needs a preset name", s.name)
	}
	s.value, s.set = value, true
	return nil
}

func runProjectCheck(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("project check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configName := flags.String("config", "", "policy path relative to the project root")
	outputFormat := flags.String("format", "text", "output format: text or json")
	disable := flags.String("disable", "", "comma-separated rule names to turn off: "+projectRuleNames())
	minimumVersion := flags.String("minimum-version", "", minimumVersionUsage)
	preset := &singleValue{name: "preset"}
	flags.Var(preset, "preset", "audit only the export preset with this exact, case-sensitive name")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	// --format is validated before anything else can fail, because its value
	// decides how every later failure is reported.
	resolvedFormat, ok := checkOutputFormat(*outputFormat, stderr)
	if !ok {
		return exitUsage
	}
	if flags.NArg() > 1 {
		return reportUsage(stderr, resolvedFormat, failure.UsageArguments, "project check accepts at most one project root")
	}
	if !checkMinimumVersion(*minimumVersion, resolvedFormat, stderr) {
		return exitUsage
	}
	root := "."
	if flags.NArg() == 1 {
		root = flags.Arg(0)
	}
	config, err := projectcheck.LoadConfig(root, *configName)
	if err != nil {
		return reportFailure(stderr, resolvedFormat, failure.ConfigInvalid, err)
	}
	disabled, err := disabledProjectRules(*disable)
	if err != nil {
		return reportUsage(stderr, resolvedFormat, failure.UsageArguments, err.Error())
	}
	checker, err := projectcheck.NewChecker(config)
	if err != nil {
		return reportFailure(stderr, resolvedFormat, failure.ConfigInvalid, err)
	}
	inventory, err := project.LoadExportInventory(root)
	if err != nil {
		return reportFailure(stderr, resolvedFormat, failure.ProjectLoad, err)
	}
	report, err := checker.Check(inventory, projectcheck.Options{Preset: preset.value, Disable: disabled})
	if err != nil {
		return reportFailure(stderr, resolvedFormat, failure.AnalysisFailed, err)
	}

	if resolvedFormat == formatJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			return reportFailure(stderr, resolvedFormat, failure.OutputWrite, fmt.Errorf("write report: %w", err))
		}
	} else {
		writer := bufio.NewWriter(stdout)
		writeProjectReport(writer, report)
		if err := writer.Flush(); err != nil {
			return reportFailure(stderr, resolvedFormat, failure.OutputWrite, fmt.Errorf("write report: %w", err))
		}
	}
	if report.Failed() {
		return 1
	}
	return 0
}

// writeProjectReport renders the report as text. Each finding is a block: who
// and how serious, what and how much, one representative path, and a remedy.
func writeProjectReport(writer io.Writer, report projectcheck.Report) {
	for _, diagnostic := range report.Diagnostics {
		fmt.Fprintf(writer, "%s  %s  %s\n", diagnostic.Preset, diagnostic.Severity, diagnostic.Rule)
		fmt.Fprintln(writer, diagnostic.Message)
		if len(diagnostic.Paths) > 0 {
			fmt.Fprintf(writer, "Example  %s\n", diagnostic.Paths[0])
		}
		if diagnostic.Suggestion != "" {
			fmt.Fprintln(writer, diagnostic.Suggestion)
		}
		fmt.Fprintln(writer)
	}
	for _, checked := range report.CheckedPresets {
		fmt.Fprintf(writer, "%s: %d candidate files, %d selected source bytes (an estimate, not the pack size)\n",
			checked.Name, checked.CandidateCount, checked.SourceBytes)
	}
	for _, skipped := range report.SkippedPresets {
		fmt.Fprintf(writer, "%s: skipped, %s\n", skipped.Name, skipped.Reason)
	}
	if len(report.Diagnostics) == 0 {
		fmt.Fprintf(writer, "project check passed (%d presets checked)\n", len(report.CheckedPresets))
		return
	}
	fmt.Fprintf(writer, "project check: %d findings across %d checked presets\n",
		len(report.Diagnostics), len(report.CheckedPresets))
}

func projectRuleNames() string {
	var names []string
	for _, rule := range projectcheck.Rules() {
		names = append(names, rule.Name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// disabledProjectRules parses --disable, rejecting a name no rule has so a
// typo fails loudly rather than silently turning nothing off.
func disabledProjectRules(value string) ([]string, error) {
	var disabled []string
	for _, name := range strings.Split(value, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if !projectcheck.IsRule(name) {
			return nil, fmt.Errorf("--disable names unknown rule %q", name)
		}
		disabled = append(disabled, name)
	}
	return disabled, nil
}
