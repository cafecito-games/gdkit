package scene

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cafecito-games/gdkit/internal/atomicwrite"
	"github.com/cafecito-games/gdkit/project"
	"github.com/stretchr/testify/require"
)

const brokenHost = host + `[node name="Added" type="Button" parent="Menu/Items"]
`

func repairProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, src := range map[string]string{"project.godot": "", "menu.tscn": menu, "inner.tscn": inner, "host.tscn": brokenHost} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(src), 0644))
	}
	return root
}

func planProject(t *testing.T, root string) (Report, Repair) {
	t.Helper()
	snap, err := project.Load(project.Config{Root: root, Scenes: true, SceneEdits: true, FollowDirectorySymlinks: true})
	require.NoError(t, err)
	return Plan(snap, true)
}

func TestRepairIncompleteHost(t *testing.T) {
	root := repairProject(t)
	path := filepath.Join(root, "host.tscn")
	src := brokenHost + `[node name="Unknown" instance=ExtResource("missing") parent="."]`
	require.NoError(t, os.WriteFile(path, []byte(src), 0644))
	report, plan := planProject(t, root)
	require.Len(t, report.Diagnostics, 2)
	require.Empty(t, plan.Diff())
	written, err := plan.Apply()
	require.NoError(t, err)
	require.Empty(t, written)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, src, string(data))
}

func TestRepairPreservesBOMAndCRLF(t *testing.T) {
	root := repairProject(t)
	path := filepath.Join(root, "host.tscn")
	src := "\ufeff" + strings.ReplaceAll(brokenHost, "\n", "\r\n")
	require.NoError(t, os.WriteFile(path, []byte(src), 0644))
	_, plan := planProject(t, root)
	written, err := plan.Apply()
	require.NoError(t, err)
	require.Equal(t, []string{"host.tscn"}, written)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, src+"\r\n[editable path=\"Menu\"]\r\n", string(data))
}

func TestRepairPreflightsChanges(t *testing.T) {
	root := repairProject(t)
	second := filepath.Join(root, "second.tscn")
	require.NoError(t, os.WriteFile(second, []byte(brokenHost), 0644))
	_, plan := planProject(t, root)
	require.NoError(t, os.WriteFile(second, []byte(brokenHost+"; new edit"), 0644))
	written, err := plan.Apply()
	require.ErrorIs(t, err, atomicwrite.ErrChangedOnDisk)
	require.Empty(t, written)
	data, err := os.ReadFile(filepath.Join(root, "host.tscn"))
	require.NoError(t, err)
	require.Equal(t, brokenHost, string(data))
}

func TestRepairRefusesRetargetedMount(t *testing.T) {
	root := repairProject(t)
	link := filepath.Join(root, "linked")
	first, second := t.TempDir(), t.TempDir()
	for _, dir := range []string{first, second} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "other.tscn"), []byte(brokenHost), 0644))
	}
	if err := os.Symlink(first, link); err != nil {
		t.Skipf("cannot symlink: %v", err)
	}
	_, plan := planProject(t, root)
	require.NoError(t, os.Remove(link))
	require.NoError(t, os.Symlink(second, link))
	written, err := plan.Apply()
	require.ErrorIs(t, err, atomicwrite.ErrChangedOnDisk)
	require.Empty(t, written)
}
