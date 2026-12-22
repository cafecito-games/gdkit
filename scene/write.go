package scene

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cafecito-games/gdkit/internal/atomicwrite"
	"github.com/cafecito-games/gdkit/internal/textdiff"
	"github.com/cafecito-games/gdkit/project"
	"github.com/cafecito-games/gdparser/textresource"
)

// Repair is a verified set of scene edits. Only Plan can populate it.
type Repair struct {
	root  string
	edits []edit
}

type edit struct {
	path  string
	file  project.SceneFile
	after []byte
}

// Plan checks a snapshot loaded with Scenes and SceneEdits. Keep all findings
// for preview, but never offer a partial repair of an incomplete host.
func Plan(snapshot *project.Snapshot, includeMounted bool) (Report, Repair) {
	report := Check(snapshot)
	repair := Repair{root: snapshot.Root}
	for start := 0; start < len(report.Diagnostics); {
		end := start + 1
		path := report.Diagnostics[start].Path
		for end < len(report.Diagnostics) && report.Diagnostics[end].Path == path {
			end++
		}
		group := report.Diagnostics[start:end]
		start = end
		file, ok := snapshot.SceneFiles[path]
		reason := ""
		switch {
		case !ok:
			reason = "original scene bytes unavailable"
		case file.Mounted && !includeMounted:
			reason = "mounted scene is read-only without --include-mounted"
		default:
			for _, d := range group {
				if d.Rule != MissingEditable {
					reason = "scene analysis is incomplete"
					break
				}
			}
		}
		if reason == "" {
			after, valid := appendMarkers(path, file.Source, group)
			if valid {
				repair.edits = append(repair.edits, edit{path, file, after})
				continue
			}
			reason = "could not verify editable markers"
		}
		for i := range group {
			if group[i].Rule == MissingEditable {
				group[i].Message += " (skipped: " + reason + ")"
			}
		}
	}
	return report, repair
}

// Append only, preserving comments, BOM, and the existing newline convention.
// Reparse the candidate and require every intended path to round-trip.
func appendMarkers(path string, source []byte, findings []Diagnostic) ([]byte, bool) {
	newline := "\n"
	if bytes.Contains(source, []byte("\r\n")) {
		newline = "\r\n"
	}
	out := bytes.NewBuffer(bytes.Clone(source))
	if !bytes.HasSuffix(source, []byte("\n")) {
		out.WriteString(newline)
	}
	if !bytes.HasSuffix(out.Bytes(), []byte(newline+newline)) {
		out.WriteString(newline)
	}
	seen := map[string]bool{}
	for _, d := range findings {
		if seen[d.Target] {
			continue
		}
		seen[d.Target] = true
		fmt.Fprintf(out, "[editable path=%q]%s", d.Target, newline)
	}
	doc, err := textresource.ParseFile(path, out.Bytes())
	if err != nil {
		return nil, false
	}
	parsed := parse(path, doc, nil)
	if parsed.problem != "" {
		return nil, false
	}
	for target := range seen {
		if !parsed.editable[target] {
			return nil, false
		}
	}
	return out.Bytes(), true
}

// Remaining keeps diagnostics for every scene that was skipped or failed.
// A planned edit addresses all diagnostics in its scene together.
func (report Report) Remaining(written []string) Report {
	fixed := make(map[string]bool, len(written))
	for _, path := range written {
		fixed[path] = true
	}
	remaining := Report{Checked: report.Checked, Diagnostics: []Diagnostic{}}
	for _, d := range report.Diagnostics {
		if !fixed[d.Path] {
			remaining.Diagnostics = append(remaining.Diagnostics, d)
		}
	}
	return remaining
}

// Diff renders exactly the edits that Apply would attempt.
func (r Repair) Diff() string {
	var diff strings.Builder
	for _, e := range r.edits {
		diff.WriteString(textdiff.Unified("a/"+e.path, "b/"+e.path, e.file.Source, e.after))
	}
	return diff.String()
}

// Apply preflights all targets before replacing any. Resolve the directory
// once so a subsequent mount retarget cannot redirect the rename. A scene
// mounted twice can share a write only when both edits agree.
func (r Repair) Apply() ([]string, error) {
	written := []string{}
	targets := map[string][]byte{}
	names := make([]string, len(r.edits))
	for i, e := range r.edits {
		name := filepath.Join(r.root, filepath.FromSlash(e.path))
		dir, err := filepath.EvalSymlinks(filepath.Dir(name))
		if err != nil {
			return written, fmt.Errorf("resolve %s: %w", e.path, err)
		}
		target := filepath.Join(dir, filepath.Base(name))
		info, err := os.Lstat(target)
		if err != nil {
			return written, fmt.Errorf("stat %s: %w", e.path, err)
		}
		if !info.Mode().IsRegular() || !os.SameFile(info, e.file.Info) {
			return written, fmt.Errorf("%s: %w", e.path, atomicwrite.ErrChangedOnDisk)
		}
		data, err := os.ReadFile(target)
		if err != nil {
			return written, fmt.Errorf("read %s: %w", e.path, err)
		}
		if !bytes.Equal(data, e.file.Source) {
			return written, fmt.Errorf("%s: %w", e.path, atomicwrite.ErrChangedOnDisk)
		}
		if prior, ok := targets[target]; ok {
			if !bytes.Equal(prior, e.after) {
				return written, fmt.Errorf("%s: conflicting repairs through directory aliases", e.path)
			}
			continue
		}
		targets[target] = e.after
		names[i] = target
	}
	for i, e := range r.edits {
		if names[i] != "" {
			if err := atomicwrite.Replace(names[i], ".gdkit-scene-*", e.file.Source, e.after); err != nil {
				return written, fmt.Errorf("write %s: %w", e.path, err)
			}
		}
		written = append(written, e.path)
	}
	return written, nil
}
