package main

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSceneCheck(t *testing.T) {
	root := t.TempDir()
	writeCLIFile(t, root, "project.godot", "")
	writeCLIFile(t, root, ".gdkitignore", "menu.tscn\n")
	writeCLIFile(t, root, "menu.tscn", `[gd_scene format=3]
[node name="Root" type="Control"]
[node name="Items" parent="." type="Node"]
`)
	host := `[gd_scene format=3]
[ext_resource type="PackedScene" path="menu.tscn" id="1"]
[node name="Host" type="Node"]
[node name="Menu" parent="." instance=ExtResource("1")]
[node name="Added" type="Button" parent="Menu/Items"]
`
	writeCLIFile(t, root, "host.tscn", host)
	var out, err bytes.Buffer
	require.Equal(t, 1, run([]string{"scene", "check", root}, &out, &err), err.String())
	require.Contains(t, out.String(), `host.tscn:5: Error: node "Added"`)
	require.Contains(t, out.String(), `[editable path="Menu"]`)
	out.Reset()
	writeCLIFile(t, root, "host.tscn", host+"[editable path=\"Menu\"]\n")
	require.Equal(t, 0, run([]string{"scene", "check", "--format", "json", root}, &out, &err))
	require.JSONEq(t, `{"checked":1,"diagnostics":[]}`, out.String())
	out.Reset()
	require.Equal(t, 2, run([]string{"scene", "check", "--format", "json", root, root}, &out, &err))
	require.Empty(t, out.String())
	require.Contains(t, err.String(), "usage.arguments")
}

func TestSceneIncompleteJSON(t *testing.T) {
	root := t.TempDir()
	writeCLIFile(t, root, "project.godot", "")
	writeCLIFile(t, root, "a.tscn", "[gd_scene")
	writeCLIFile(t, root, "b.tscn", `[gd_scene format=3]
[ext_resource type="PackedScene" path="missing.tscn" id="1"]
[node name="Host" instance=ExtResource("1")]`)
	var out, err bytes.Buffer
	require.Equal(t, 1, run([]string{"scene", "check", "--format", "json", root}, &out, &err))
	require.Empty(t, err.String())
	require.JSONEq(t, `{"checked":2,"diagnostics":[
 {"path":"a.tscn","rule":"scene.incomplete","line":1,"target":"a.tscn","symbol":"","message":"a.tscn: cannot parse scene"},
 {"path":"b.tscn","rule":"scene.incomplete","line":3,"target":"missing.tscn","symbol":"Host","message":"node \"Host\": missing scene missing.tscn"}
 ]}`, out.String())
}

func TestSceneCheckMountedScenes(t *testing.T) {
	root := t.TempDir()
	writeCLIFile(t, root, "project.godot", "")
	const host = `[gd_scene format=3]

[ext_resource type="PackedScene" path="res://shared/menu.tscn" id="1"]

[node name="Host" type="Control"]

[node name="Menu" parent="." instance=ExtResource("1")]

[node name="Added" type="Button" parent="Menu/Items"]
`
	mountCLIAddon(t, root, "shared", map[string]string{
		"host.tscn": host,
		"menu.tscn": `[gd_scene format=3]
[node name="Menu" type="VBoxContainer"]
[node name="Items" type="VBoxContainer" parent="."]`,
	})
	var out, stderr bytes.Buffer
	require.Equal(t, 1, run([]string{"scene", "check", root}, &out, &stderr), out.String()+stderr.String())
	require.Contains(t, out.String(), `shared/host.tscn:9: Error: node "Added"`)
	require.Contains(t, out.String(), `[editable path="Menu"] (scene.missing-editable)`)
	require.Contains(t, out.String(), "1 findings in 2 checked scenes")

	// Ignoring the entire mount must still leave its menu available to a
	// selected host whose reference uses the project's res:// namespace.
	writeCLIFile(t, root, ".gdkitignore", "shared/\n")
	writeCLIFile(t, root, "local.tscn", host+"[editable path=\"Menu\"]\n")
	out.Reset()
	require.Equal(t, 0, run([]string{"scene", "check", "--format", "json", root}, &out, &stderr), out.String()+stderr.String())
	require.JSONEq(t, `{"checked":1,"diagnostics":[]}`, out.String())
	require.Empty(t, stderr.String())
}
