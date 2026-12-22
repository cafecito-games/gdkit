package scene

import (
	"fmt"
	"strings"

	"github.com/cafecito-games/gdkit/project"
)

const (
	MissingEditable = "scene.missing-editable"
	Incomplete      = "scene.incomplete"
)

type Diagnostic struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Rule    string `json:"rule"`
	Symbol  string `json:"symbol"`
	Target  string `json:"target"`
	Message string `json:"message"`
}

type Report struct {
	Checked     int          `json:"checked"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

type checker struct {
	docs     map[string]*document
	problems map[string]string
}

// Check uses a snapshot loaded with project.Config.Scenes.
func Check(snapshot *project.Snapshot) Report {
	c := checker{index(snapshot.Scenes), map[string]string{}}
	report := Report{len(snapshot.SelectedScenes), []Diagnostic{}}
	for _, path := range snapshot.SelectedScenes {
		d := c.docs[path]
		if d == nil || d.problem != "" {
			report.Diagnostics = append(report.Diagnostics, Diagnostic{path, 1, Incomplete, "", path, c.problem(path)})
			continue
		}
		for _, n := range d.nodes {
			problem := n.problem
			if n.target != "" {
				problem = c.problem(n.target)
			}
			lookup := n.parent
			if n.override {
				lookup = n.path
			}
			if problem != "" {
				report.Diagnostics = append(report.Diagnostics, Diagnostic{path, n.line, Incomplete, n.name, n.target, fmt.Sprintf("node %q: %s", n.name, problem)})
			}
			if lookup == "" {
				continue
			}
			required, ok := c.entered(d, lookup)
			if !ok {
				report.Diagnostics = append(report.Diagnostics, Diagnostic{path, n.line, Incomplete, n.name, lookup, fmt.Sprintf("cannot resolve node path %q for %q", lookup, n.name)})
				continue
			}
			for _, target := range required {
				if !d.editable[target] {
					msg := fmt.Sprintf("node %q enters non-editable instance %q and risks losing changes on export. Add [editable path=%q]", n.name, target, target)
					report.Diagnostics = append(report.Diagnostics, Diagnostic{path, n.line, MissingEditable, n.name, target, msg})
				}
			}
		}
	}
	return report
}

// Check dependencies even if no host node references their internals.
// A provisional entry catches recursion. Completed entries are reusable.
func (c checker) problem(path string) string {
	if p, seen := c.problems[path]; seen {
		return p
	}
	d := c.docs[path]
	if d == nil {
		return "missing scene " + path
	}
	if d.problem != "" {
		return path + ": " + d.problem
	}
	c.problems[path] = "cyclic scene reference to " + path
	for _, n := range d.nodes {
		problem := n.problem
		if n.target != "" {
			problem = c.problem(n.target)
		}
		if problem != "" {
			if n.problem != "" {
				problem = path + ": " + problem
			}
			c.problems[path] = problem
			return problem
		}
	}
	c.problems[path] = ""
	return ""
}

// A layer contributes local nodes below a host-relative prefix. Inherited
// scenes share their root's prefix and require no extra editable marker.
type layer struct {
	doc    *document
	prefix string
}

func (c checker) entered(host *document, lookup string) ([]string, bool) {
	var layers []layer
	var instances []string
	add := func(d *document, prefix string) bool {
		// An unrelated broken instance is reported by problem but should
		// not prevent tracing a known branch. Only follow this base chain.
		seen := map[*document]bool{}
		for {
			if d == nil || d.problem != "" || seen[d] {
				return false
			}
			seen[d] = true
			layers = append(layers, layer{d, prefix})
			base := d.nodes[0]
			if base.problem != "" {
				return false
			}
			if base.target == "" {
				return true
			}
			d = c.docs[base.target]
		}
	}
	if !add(host, "") {
		return nil, false
	}
	current := ""
	pending := len(layers)
	for part := range strings.SplitSeq(lookup, "/") {
		current = join(current, part)
		var found *node
		// Local additions take precedence over the instanced scene. A child
		// attached to its root does not enter it, even several levels down
		// that child's own subtree.
		for i, l := range layers {
			n := l.doc.local[strings.TrimPrefix(current, l.prefix)]
			if n == nil {
				continue
			}
			found = n
			// Only the immediately preceding segment can be an
			// instance whose internals we have yet to enter.
			if i >= pending {
				instances = append(instances, strings.TrimSuffix(l.prefix, "/"))
			}
			layers = layers[:i+1]
			pending = len(layers)
			break
		}
		if found == nil || found.problem != "" {
			return nil, false
		}
		if found.target != "" && current != lookup {
			if !add(c.docs[found.target], current+"/") {
				return nil, false
			}
		}
	}
	return instances, true
}
