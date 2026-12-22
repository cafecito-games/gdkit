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
		return runSceneCommand("check", nil, stdout, stderr)
	}
	switch args[0] {
	case "check", "write":
		return runSceneCommand(args[0], args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usageText)
		return 0
	default:
		// "gdkit scene ." and "gdkit scene --format json" both mean check.
		return runSceneCommand("check", args, stdout, stderr)
	}
}

func runSceneCommand(command string, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("scene "+command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	var diff bool
	if command == "check" {
		flags.BoolVar(&diff, "diff", false, "preview repairs as a unified diff")
	}
	mounted := flags.Bool("include-mounted", false, "allow repairs through directory symlinks, including outside the project")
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
		return reportUsage(stderr, resolvedFormat, failure.UsageArguments, "scene "+command+" accepts at most one project root")
	}
	if !checkMinimumVersion(*minimumVersion, resolvedFormat, stderr) {
		return exitUsage
	}
	if diff && resolvedFormat == formatJSON {
		return reportUsage(stderr, resolvedFormat, failure.UsageArguments, "--diff cannot be combined with --format json")
	}
	writing := command == "write"
	root := "."
	if flags.NArg() == 1 {
		root = flags.Arg(0)
	}
	snapshot, err := project.Load(project.Config{
		Root:                    root,
		Scenes:                  true,
		SceneEdits:              writing || diff,
		FollowDirectorySymlinks: true,
		Selection:               &project.Selection{HonorIgnoreFile: true},
	})
	if err != nil {
		return reportFailure(stderr, resolvedFormat, failure.ProjectLoad, err)
	}
	var report scene.Report
	var repair scene.Repair
	if writing || diff {
		report, repair = scene.Plan(snapshot, *mounted)
	} else {
		report = scene.Check(snapshot)
	}
	var written []string
	var applyErr error
	if writing {
		written, applyErr = repair.Apply()
		report = report.Remaining(written)
	}
	if resolvedFormat == formatJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		var result any = report
		if writing {
			result = struct {
				scene.Report
				Written []string `json:"written"`
			}{report, written}
		}
		if err := encoder.Encode(result); err != nil {
			return reportFailure(stderr, resolvedFormat, failure.OutputWrite, fmt.Errorf("write report: %w", err))
		}
	} else {
		writer := bufio.NewWriter(stdout)
		for _, path := range written {
			fmt.Fprintln(writer, "updated", path)
		}
		for _, diagnostic := range report.Diagnostics {
			fmt.Fprintf(writer, "%s:%d: Error: %s (%s)\n", diagnostic.Path, diagnostic.Line, diagnostic.Message, diagnostic.Rule)
		}
		if diff {
			fmt.Fprint(writer, repair.Diff())
		}
		if writing {
			fmt.Fprintf(writer, "scene write: %d updated, %d remaining findings\n", len(written), len(report.Diagnostics))
		} else {
			fmt.Fprintf(writer, "scene check: %d findings in %d checked scenes\n", len(report.Diagnostics), report.Checked)
		}
		if err := writer.Flush(); err != nil {
			return reportFailure(stderr, resolvedFormat, failure.OutputWrite, fmt.Errorf("write report: %w", err))
		}
	}
	if applyErr != nil {
		return reportFailure(stderr, resolvedFormat, failure.FileWrite, applyErr)
	}
	if len(report.Diagnostics) > 0 {
		return 1
	}
	return 0
}
