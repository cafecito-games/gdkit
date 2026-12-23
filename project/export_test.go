package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cafecito-games/gdkit/internal/failure"
)

func writeExportFile(t *testing.T, root, name, contents string) {
	t.Helper()
	absolute := filepath.Join(root, filepath.FromSlash(name))
	require.NoError(t, os.MkdirAll(filepath.Dir(absolute), 0o755))
	require.NoError(t, os.WriteFile(absolute, []byte(contents), 0o644))
}

func exportProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeExportFile(t, root, ManifestFileName, "config_version=5\n")
	writeExportFile(t, root, PresetsFileName, "[preset.0]\nname=\"Linux\"\n")
	return root
}

func exportPaths(inventory *ExportInventory) []string {
	paths := make([]string, 0, len(inventory.Files))
	for _, file := range inventory.Files {
		paths = append(paths, file.Path)
	}
	return paths
}

func TestExportInventoryScansWhatGodotScans(t *testing.T) {
	root := exportProject(t)
	writeExportFile(t, root, "content/runtime.json", "{\"items\": []}\n")
	writeExportFile(t, root, "content/.hidden.json", "{}")
	writeExportFile(t, root, ".hidden/secret.json", "{}")
	writeExportFile(t, root, ".godot/imported/cache.json", "{}")
	writeExportFile(t, root, "ignored/.gdignore", "")
	writeExportFile(t, root, "ignored/deep/data.json", "{}")
	writeExportFile(t, root, "nested/project.godot", "config_version=5\n")
	writeExportFile(t, root, "nested/data.json", "{}")
	// .gdkitignore hides files from gdkit's other tools and from nothing Godot
	// exports.
	writeExportFile(t, root, IgnoreFileName, "content/\n")
	require.NoError(t, os.Symlink("runtime.json", filepath.Join(root, "content", "link.json")))

	inventory, err := LoadExportInventory(root)
	require.NoError(t, err)
	assert.Equal(t, []string{
		".gdkitignore", "content/.hidden.json", "content/runtime.json", "export_presets.cfg", "project.godot",
	}, exportPaths(inventory))
	assert.Equal(t, int64(14), inventory.Files[2].Size)
	assert.True(t, inventory.HasDirectory("content"))
	assert.True(t, inventory.HasFile("content/runtime.json"))
	assert.False(t, inventory.HasDirectory("ignored"))
	assert.False(t, inventory.HasDirectory("nested"))
	assert.False(t, inventory.HasDirectory(".hidden"))
	assert.False(t, inventory.HasFile("content/link.json"))
	assert.Equal(t, "config_version=5\n", string(inventory.Manifest))
	require.NoError(t, inventory.Verify())
}

func TestExportInventoryKeepsEveryLogicalAliasOfAMountedDirectory(t *testing.T) {
	root := exportProject(t)
	external := t.TempDir()
	writeExportFile(t, external, "Versions/A/Modules/data.json", "{\"a\": 1}\n")
	require.NoError(t, os.Symlink("A", filepath.Join(external, "Versions", "Current")))
	require.NoError(t, os.Symlink(filepath.Join("Versions", "Current", "Modules"), filepath.Join(external, "Modules")))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "addons"), 0o755))
	require.NoError(t, os.Symlink(external, filepath.Join(root, "addons", "kit")))

	inventory, err := LoadExportInventory(root)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"addons/kit/Modules/data.json",
		"addons/kit/Versions/A/Modules/data.json",
		"addons/kit/Versions/Current/Modules/data.json",
		"export_presets.cfg", "project.godot",
	}, exportPaths(inventory))
	assert.True(t, inventory.HasDirectory("addons/kit/Versions/Current"))

	first, err := inventory.ContentDigest("addons/kit/Modules/data.json")
	require.NoError(t, err)
	second, err := inventory.ContentDigest("addons/kit/Versions/A/Modules/data.json")
	require.NoError(t, err)
	assert.Equal(t, first, second)
}

func TestExportInventoryFailsClosed(t *testing.T) {
	tests := []struct {
		name    string
		arrange func(t *testing.T, root string)
		message string
	}{
		{"missing manifest", func(t *testing.T, root string) {
			require.NoError(t, os.Remove(filepath.Join(root, ManifestFileName)))
		}, "read project.godot"},
		{"missing presets", func(t *testing.T, root string) {
			require.NoError(t, os.Remove(filepath.Join(root, PresetsFileName)))
		}, "read export_presets.cfg"},
		{"presets is a directory", func(t *testing.T, root string) {
			require.NoError(t, os.Remove(filepath.Join(root, PresetsFileName)))
			require.NoError(t, os.Mkdir(filepath.Join(root, PresetsFileName), 0o755))
		}, "read export_presets.cfg"},
		{"unparseable manifest", func(t *testing.T, root string) {
			writeExportFile(t, root, ManifestFileName, "[application\n")
		}, "parse project.godot"},
		{"dangling ignore marker", func(t *testing.T, root string) {
			writeExportFile(t, root, "addons/kit/data.json", "{}")
			require.NoError(t, os.Symlink("absent", filepath.Join(root, "addons", "kit", ".gdignore")))
		}, "resolve symlink addons/kit/.gdignore"},
		{"dangling project marker", func(t *testing.T, root string) {
			writeExportFile(t, root, "addons/kit/data.json", "{}")
			require.NoError(t, os.Symlink("absent", filepath.Join(root, "addons", "kit", "project.godot")))
		}, "resolve symlink addons/kit/project.godot"},
		{"broken link", func(t *testing.T, root string) {
			require.NoError(t, os.Symlink("absent", filepath.Join(root, "dangling")))
		}, "resolve symlink dangling"},
		{"directory cycle", func(t *testing.T, root string) {
			require.NoError(t, os.Mkdir(filepath.Join(root, "loop"), 0o755))
			require.NoError(t, os.Symlink("..", filepath.Join(root, "loop", "back")))
		}, "symlink loop/back closes a directory cycle back to ."},
		{"unreadable directory", func(t *testing.T, root string) {
			if os.Getuid() == 0 {
				t.Skip("root reads every directory")
			}
			locked := filepath.Join(root, "locked")
			require.NoError(t, os.Mkdir(locked, 0o000))
			t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
		}, "read directory locked"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := exportProject(t)
			test.arrange(t, root)
			_, err := LoadExportInventory(root)
			require.ErrorContains(t, err, test.message)
		})
	}
}

// Godot asks whether a marker file exists, which follows a link and is false
// for a directory.
func TestExportInventoryDecidesMarkersTheWayGodotDoes(t *testing.T) {
	root := exportProject(t)
	writeExportFile(t, root, "markers/real.gdignore", "")
	writeExportFile(t, root, "linked/data.json", "{}")
	require.NoError(t, os.Symlink(filepath.Join("..", "markers", "real.gdignore"), filepath.Join(root, "linked", ".gdignore")))
	writeExportFile(t, root, "directory/data.json", "{}")
	require.NoError(t, os.Mkdir(filepath.Join(root, "directory", ".gdignore"), 0o755))
	writeExportFile(t, root, "directory/project.godot/inner.json", "{}")

	writeExportFile(t, root, "device/data.json", "{}")
	require.NoError(t, os.Symlink(os.DevNull, filepath.Join(root, "device", "project.godot")))

	inventory, err := LoadExportInventory(root)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"device/data.json", "directory/data.json", "directory/project.godot/inner.json",
		"export_presets.cfg", "markers/real.gdignore", "project.godot",
	}, exportPaths(inventory))
}

// A project can turn the hidden data directory off, and Godot then keeps its
// cache in a directory with no dot for the hidden rule to catch.
func TestExportInventorySkipsTheVisibleProjectDataDirectory(t *testing.T) {
	root := exportProject(t)
	writeExportFile(t, root, "godot/imported/cache.json", "{}")
	writeExportFile(t, root, "addons/godot/data.json", "{}")

	inventory, err := LoadExportInventory(root)
	require.NoError(t, err)
	assert.Contains(t, exportPaths(inventory), "godot/imported/cache.json")

	for _, manifest := range []string{
		"config_version=5\n\n[application]\n\nconfig/use_hidden_project_data_directory=false\n",
		"config_version=5\napplication/config/use_hidden_project_data_directory=false\n",
		"config_version=5\n\n[application/config]\n\nuse_hidden_project_data_directory=false\n",
	} {
		writeExportFile(t, root, ManifestFileName, manifest)
		inventory, err = LoadExportInventory(root)
		require.NoError(t, err)
		assert.Equal(t, []string{"addons/godot/data.json", "export_presets.cfg", "project.godot"}, exportPaths(inventory), manifest)
		assert.False(t, inventory.HasDirectory("godot"))
	}
	writeExportFile(t, root, ManifestFileName,
		"config_version=5\n\n[application]\n\nconfig/use_hidden_project_data_directory=true\n")
	inventory, err = LoadExportInventory(root)
	require.NoError(t, err)
	assert.Contains(t, exportPaths(inventory), "godot/imported/cache.json")
}

func TestVerifyFileRejectsAFileThatCannotBeReadOrChanged(t *testing.T) {
	root := exportProject(t)
	writeExportFile(t, root, "data/a.json", "{}")
	inventory, err := LoadExportInventory(root)
	require.NoError(t, err)
	require.NoError(t, inventory.VerifyFile("data/a.json"))
	require.ErrorContains(t, inventory.VerifyFile("data/absent.json"), "not an inventoried file")
	writeExportFile(t, root, "data/a.json", "{\"grown\": true}")
	require.ErrorContains(t, inventory.VerifyFile("data/a.json"), "read data/a.json: changed during the scan")
	writeExportFile(t, root, PresetsFileName, "[preset.0]\nname=\"Renamed\"\n")
	require.ErrorContains(t, inventory.Verify(), "read export_presets.cfg: changed during the scan")
}

// A link put where a file was is not the file, even when it names it, and a
// FIFO must be refused before an open that would never return.
func TestVerificationRefusesAReplacementWithoutOpeningIt(t *testing.T) {
	replacements := map[string]func(t *testing.T, absolute string){
		"link to the original": func(t *testing.T, absolute string) {
			require.NoError(t, os.Rename(absolute, absolute+".old"))
			require.NoError(t, os.Symlink("a.json.old", absolute))
		},
	}
	for name, replace := range replacements {
		t.Run(name, func(t *testing.T) {
			root := exportProject(t)
			writeExportFile(t, root, "data/a.json", "{}")
			inventory, err := LoadExportInventory(root)
			require.NoError(t, err)
			replace(t, filepath.Join(root, "data", "a.json"))
			require.ErrorContains(t, inventory.VerifyFile("data/a.json"), "read data/a.json: changed during the scan")
			_, err = inventory.ContentDigest("data/a.json")
			require.ErrorContains(t, err, "read data/a.json: changed during the scan")
		})
	}
}

func TestExportInventoryLabelsAnUnparseableManifest(t *testing.T) {
	root := exportProject(t)
	writeExportFile(t, root, ManifestFileName, "[application\n")
	_, err := LoadExportInventory(root)
	labelled, ok := failure.Of(err)
	require.True(t, ok)
	assert.Equal(t, failure.ProjectLoad, labelled.Kind)
	assert.Equal(t, ManifestFileName, labelled.Path)
}

func TestExportInventoryDoesNotResolveALinkGodotWouldNotEnter(t *testing.T) {
	root := exportProject(t)
	require.NoError(t, os.Symlink("absent", filepath.Join(root, ".dangling")))
	_, err := LoadExportInventory(root)
	require.NoError(t, err)
}

func TestContentDigestRejectsAFileThatChangedAfterTheWalk(t *testing.T) {
	changes := map[string]func(t *testing.T, absolute string){
		"rewritten in place": func(t *testing.T, absolute string) {
			require.NoError(t, os.WriteFile(absolute, []byte("{\"items\": [1, 2]}\n"), 0o644))
		},
		"removed": func(t *testing.T, absolute string) {
			require.NoError(t, os.Remove(absolute))
		},
		"replaced by a directory": func(t *testing.T, absolute string) {
			require.NoError(t, os.Remove(absolute))
			require.NoError(t, os.Mkdir(absolute, 0o755))
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			root := exportProject(t)
			writeExportFile(t, root, "content/runtime.json", "{\"items\": []}\n")
			absolute := filepath.Join(root, "content", "runtime.json")
			inventory, err := loadExportInventory(root, loaderHooks{beforeFileRead: func(logical string) {
				require.Equal(t, "content/runtime.json", logical)
				change(t, absolute)
			}})
			require.NoError(t, err)
			_, err = inventory.ContentDigest("content/runtime.json")
			require.ErrorContains(t, err, "read content/runtime.json")
			assert.NotContains(t, err.Error(), root)
		})
	}
}

func TestContentDigestRefusesAPathTheWalkDidNotInventory(t *testing.T) {
	inventory, err := LoadExportInventory(exportProject(t))
	require.NoError(t, err)
	_, err = inventory.ContentDigest("../outside.json")
	require.ErrorContains(t, err, "not an inventoried file")
}

func TestExportInventoryVerifyRejectsARetargetedMount(t *testing.T) {
	root := exportProject(t)
	first, second := t.TempDir(), t.TempDir()
	writeExportFile(t, first, "data.json", "{}")
	writeExportFile(t, second, "data.json", "{}")
	link := filepath.Join(root, "mount")
	require.NoError(t, os.Symlink(first, link))

	inventory, err := LoadExportInventory(root)
	require.NoError(t, err)
	require.NoError(t, inventory.Verify())
	require.NoError(t, os.Remove(link))
	require.NoError(t, os.Symlink(second, link))
	require.ErrorContains(t, inventory.Verify(), "verify mount mount: target changed during the load")
}
