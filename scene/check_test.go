package scene

import (
	"fmt"
	"testing"

	"github.com/cafecito-games/gdkit/project"
	tr "github.com/cafecito-games/gdparser/textresource"
	"github.com/stretchr/testify/require"
)

const inner = `[gd_scene format=3 uid="uid://abc"]
[node name="Root" type="Node"]
[node name="Body" type="Node" parent="."]
`
const menu = `[gd_scene format=3]
[ext_resource type="PackedScene" uid="uid://abc" id="1"]
[node name="Root" type="Node"]
[node name="Items" type="Node" parent="."]
[node name="Inner" parent="." instance=ExtResource("1")]
`
const header = `[gd_scene format=3]
[ext_resource type="PackedScene" path="res://menu.tscn" id="1"]
`
const host = header + `[node name="Host" type="Node"]
[node name="Menu" parent="." instance=ExtResource("1")]
`

func check(t *testing.T, source string, extra map[string]string) []Diagnostic {
	t.Helper()
	files := map[string]string{"host.tscn": source, "menu.tscn": menu, "inner.tscn": inner}
	for path, text := range extra {
		files[path] = text
	}
	snap := &project.Snapshot{SelectedScenes: []string{"host.tscn"}, Scenes: map[string]*tr.Document{}}
	for path, text := range files {
		doc, err := tr.ParseFile(path, []byte(text))
		require.NoError(t, err)
		snap.Scenes[path] = doc
	}
	report := Check(snap)
	require.Equal(t, report, Check(snap))
	return report.Diagnostics
}

func TestRepack(t *testing.T) {
	base := header + `[node name="Host" instance=ExtResource("1")]
`
	outer := `[editable path="Menu"]
`
	nested := `[editable path="Menu/Inner"]
`
	override := host + `[node name="Items" parent="Menu" index="0"]
visible = false
`
	add := func(prefix, parent string) string {
		return prefix + fmt.Sprintf("[node name=\"Added\" type=\"Node\" parent=%q]\n", parent)
	}
	deep := add(host, "Menu/Inner/Body")
	for i, tc := range []struct {
		source string
		want   []string
	}{
		{add(host, "Menu"), nil},
		{add(host, "Menu/Items"), []string{"Menu"}},
		{add(host, "Menu/Items") + outer, nil},
		{add(host, "Menu/Inner") + outer, nil},
		{deep + outer, []string{"Menu/Inner"}},
		{deep + nested, []string{"Menu"}},
		{deep + outer + nested, nil},
		{deep, []string{"Menu", "Menu/Inner"}},
		{override, []string{"Menu"}},
		{override + outer, nil},
		{add(base, "Items"), nil},
		{add(base, "Inner/Body"), []string{"Inner"}},
		{add(base, "Inner/Body") + "[editable path=\"Inner\"]\n", nil},
		{add(add(host, "Menu"), "Menu/Added"), nil},
		{add(add(host, "Menu/Items"), "Menu/Items/Added"), []string{"Menu", "Menu"}},
		{deep + outer + outer, []string{"Menu/Inner"}},
		{host + `[node name="Inner" parent="Menu" index="1"]
visible = false
`, []string{"Menu"}},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			var got []string
			for _, d := range check(t, tc.source, nil) {
				require.Equal(t, MissingEditable, d.Rule, d.Message)
				require.Equal(t, "host.tscn", d.Path)
				require.Contains(t, d.Message, fmt.Sprintf("[editable path=%q]", d.Target))
				got = append(got, d.Target)
			}
			require.Equal(t, tc.want, got)
		})
	}
}

func TestIncomplete(t *testing.T) {
	for name, extra := range map[string]map[string]string{
		"cycle":         {"menu.tscn": host},
		"missing":       {"menu.tscn": ""},
		"ambiguous UID": {"copy.tscn": inner},
		"missing UID":   {"inner.tscn": "[gd_scene format=3]\n[node name=\"Root\" type=\"Node\"]"},
		"binary": {"menu.tscn": `[gd_scene format=3]
[ext_resource type="PackedScene" path="res://other.scn" id="1"]
[node name="Root" instance=ExtResource("1")]`},
	} {
		t.Run(name, func(t *testing.T) {
			ds := check(t, host, extra)
			require.Len(t, ds, 1)
			require.Equal(t, Incomplete, ds[0].Rule)
			require.Equal(t, 4, ds[0].Line)
		})
	}
	for _, line := range []string{
		`[node name="X" parent="." instance_placeholder="res://missing.tscn"]`,
		`[node name="X" parent="." instance=ExtResource("2")]`,
		`[node name="X" parent="Menu/Unknown" type="Node"]`,
		`[node name="X" parent="Menu"]`,
	} {
		ds := check(t, host+line, nil)
		require.Len(t, ds, 1)
		require.Equal(t, Incomplete, ds[0].Rule)
	}
}

func TestIndependentInstances(t *testing.T) {
	ds := check(t, host+`[node name="Other" parent="." instance=ExtResource("1")]
[node name="A" type="Button" parent="Menu/Items"]
[node name="B" type="Button" parent="Other/Items"]
[editable path="Menu"]
`, nil)
	require.Len(t, ds, 1)
	require.Equal(t, "Other", ds[0].Target)
	require.Equal(t, "B", ds[0].Symbol)
}

func TestKnownBranchBesideMissingDependency(t *testing.T) {
	ds := check(t, host+`[node name="A" type="Button" parent="Menu/Items"]`, map[string]string{"menu.tscn": menu + `[node name="Missing" parent="." instance=ExtResource("2")]`})
	require.Len(t, ds, 2)
	require.Equal(t, Incomplete, ds[0].Rule)
	require.Equal(t, MissingEditable, ds[1].Rule)
}
