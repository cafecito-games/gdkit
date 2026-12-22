package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"github.com/cafecito-games/gdkit/internal/failure"
	"github.com/cafecito-games/gdkit/project"
	"github.com/cafecito-games/gdkit/scene"
)

func runScene(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runSceneCheck(nil, stdout, stderr)
	}
	switch args[0] {
	case "check":
		return runSceneCheck(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usageText)
		return 0
	default:
		// "gdkit scene ." and "gdkit scene --format json" both mean check.
		return runSceneCheck(args, stdout, stderr)
	}
}

func runSceneCheck(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("scene check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	outputFormat := flags.String("format", "text", "output format: text or json")
	minimumVersion := flags.String("minimum-version", "", minimumVersionUsage)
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
		return reportUsage(stderr, resolvedFormat, failure.UsageArguments, "scene check accepts at most one project root")
	}
	if !checkMinimumVersion(*minimumVersion, resolvedFormat, stderr) {
		return exitUsage
	}
	root := "."
	if flags.NArg() == 1 {
		root = flags.Arg(0)
	}
	snapshot, err := project.Load(project.Config{Root: root, Scenes: true, FollowDirectorySymlinks: true, Selection: &project.Selection{HonorIgnoreFile: true}})
	if err != nil {
		return reportFailure(stderr, resolvedFormat, failure.ProjectLoad, err)
	}
	report := scene.Check(snapshot)
	if resolvedFormat == formatJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			return reportFailure(stderr, resolvedFormat, failure.OutputWrite, fmt.Errorf("write report: %w", err))
		}
	} else {
		writer := bufio.NewWriter(stdout)
		for _, diagnostic := range report.Diagnostics {
			fmt.Fprintf(writer, "%s:%d: Error: %s (%s)\n", diagnostic.Path, diagnostic.Line, diagnostic.Message, diagnostic.Rule)
		}
		fmt.Fprintf(writer, "scene check: %d findings in %d checked scenes\n", len(report.Diagnostics), report.Checked)
		if err := writer.Flush(); err != nil {
			return reportFailure(stderr, resolvedFormat, failure.OutputWrite, fmt.Errorf("write report: %w", err))
		}
	}
	if len(report.Diagnostics) > 0 {
		return 1
	}
	return 0
}
