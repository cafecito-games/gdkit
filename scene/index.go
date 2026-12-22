// Package scene checks text scenes for changes lost when Godot repacks them.
package scene

import (
	"fmt"
	"strings"

	"github.com/cafecito-games/gdkit/internal/respath"
	tr "github.com/cafecito-games/gdparser/textresource"
)

type node struct {
	name, parent, path string
	line               int
	override           bool
	target             string
	problem            string
}

type document struct {
	nodes    []*node
	local    map[string]*node
	editable map[string]bool
	problem  string
}

func str(v tr.Value) string {
	if s, ok := v.(*tr.StringValue); ok {
		return s.Value
	}
	return ""
}

type attrs map[string]tr.Value

func attributes(s *tr.Section) (attrs, bool) {
	a := attrs{}
	for _, item := range s.Attributes {
		if a[item.Name] != nil {
			return nil, false
		}
		a[item.Name] = item.Value
	}
	return a, true
}

// Only text scene headers can identify a scene by UID. Preserve ambiguity
// instead of choosing whichever declaration the walk encountered last.
func index(scenes map[string]*tr.Document) map[string]*document {
	uids := map[string]string{}
	for path, doc := range scenes {
		if doc == nil {
			continue
		}
		for _, item := range doc.Items {
			if s, ok := item.(*tr.Section); ok && s.Type == "gd_scene" {
				a, _ := attributes(s)
				if uid := str(a["uid"]); strings.HasPrefix(uid, "uid://") && len(uid) > 6 {
					if _, seen := uids[uid]; seen {
						uids[uid] = ""
					} else {
						uids[uid] = path
					}
				}
			}
		}
	}
	result := map[string]*document{}
	for path, doc := range scenes {
		result[path] = parse(path, doc, uids)
	}
	return result
}

func parse(path string, doc *tr.Document, uids map[string]string) *document {
	d := &document{local: map[string]*node{}, editable: map[string]bool{}}
	if doc == nil {
		d.problem = "cannot parse scene"
		return d
	}
	refs := map[string]attrs{}
	header := false
	for _, item := range doc.Items {
		s, ok := item.(*tr.Section)
		if !ok {
			continue
		}
		a, unique := attributes(s)
		if !unique {
			d.problem = "duplicate section attribute"
			return d
		}
		switch s.Type {
		case "gd_scene":
			if header {
				d.problem = "duplicate scene header"
				return d
			}
			header = true
		case "ext_resource":
			id := str(a["id"])
			if _, exists := refs[id]; exists {
				refs[id] = nil
			} else {
				refs[id] = a
			}
		case "editable":
			marker := str(a["path"])
			if !validPath(marker) {
				d.problem = "invalid editable path"
				return d
			}
			d.editable[marker] = true
		case "node":
			n := &node{name: str(a["name"]), parent: str(a["parent"]), line: s.Span().Start.Line}
			if !validPath(n.name) || strings.Contains(n.name, "/") {
				d.problem = "invalid node name"
				return d
			}
			if len(d.nodes) == 0 {
				if a["parent"] != nil {
					d.problem = "missing scene root"
					return d
				}
			} else {
				if n.parent == "." {
					n.parent = ""
				} else if !validPath(n.parent) {
					d.problem = "invalid node parent"
					return d
				}
				n.path = join(n.parent, n.name)
			}
			switch {
			case a["instance_placeholder"] != nil:
				n.problem = "unsupported instance_placeholder"
			case a["instance"] != nil:
				n.target, n.problem = resolve(path, a["instance"], refs, uids)
			case a["type"] == nil:
				n.override = true
			case str(a["type"]) == "":
				n.problem = "invalid node type"
			}
			if !n.override {
				if d.local[n.path] != nil {
					d.problem = "duplicate node path"
					return d
				}
				d.local[n.path] = n
			}
			d.nodes = append(d.nodes, n)
		}
	}
	if !header || len(d.nodes) == 0 || d.nodes[0].override {
		d.problem = "missing scene header or root"
	}
	return d
}

func validPath(p string) bool {
	for part := range strings.SplitSeq(p, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func join(parent, name string) string {
	if parent == "" {
		return name
	}
	return parent + "/" + name
}

func resolve(path string, v tr.Value, refs map[string]attrs, uids map[string]string) (string, string) {
	call, ok := v.(*tr.CallValue)
	if !ok || call.Name != "ExtResource" || len(call.Arguments) != 1 {
		return "", "unsupported instance"
	}
	id, ok := call.Arguments[0].(*tr.StringValue)
	if !ok || id.Value == "" {
		return "", "invalid ExtResource ID"
	}
	ref := refs[id.Value]
	if ref == nil || str(ref["type"]) != "PackedScene" {
		return "", fmt.Sprintf("missing, ambiguous or invalid PackedScene ID %q", id.Value)
	}
	target := str(ref["path"])
	if ref["path"] == nil {
		target = str(ref["uid"])
		if !strings.HasPrefix(target, "uid://") {
			return "", "invalid scene UID"
		}
	}
	r := respath.Resolve(path, target, uids)
	if target == "" || strings.HasPrefix(target, "/") || r.Kind != respath.Project || !strings.HasSuffix(r.Path, ".tscn") {
		return "", fmt.Sprintf("unresolved or unsupported scene %q", target)
	}
	return r.Path, ""
}
