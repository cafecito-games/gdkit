package project

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/cafecito-games/gdparser/configfile"
	configast "github.com/cafecito-games/gdparser/configfile/ast"

	"github.com/cafecito-games/gdkit/internal/failure"
)

// PresetsFileName is the file Godot's editor keeps its export presets in.
const PresetsFileName = "export_presets.cfg"

// ignoreMarkerFileName is the file that makes Godot's editor skip the
// directory holding it.
const ignoreMarkerFileName = ".gdignore"

// standardResourceExtensions is every extension a Godot 4 project ships that
// its editor recognizes as a resource or imports as one. It is deliberately a
// list of what is known rather than of what to ignore: an extension nobody
// thought of is left out, which is the safe direction for the asset checker
// that reports from it and a documented limit for the export audit that
// models a pack with it.
var standardResourceExtensions = []string{
	".escn", ".gd", ".gdshader", ".gdshaderinc", ".res", ".scn", ".tres", ".tscn",
	".bmp", ".dds", ".exr", ".hdr", ".jpeg", ".jpg", ".ktx", ".png", ".svg", ".tga", ".webp",
	".aac", ".flac", ".mp3", ".ogg", ".wav",
	".fnt", ".otf", ".ttf", ".woff", ".woff2",
	".dae", ".fbx", ".glb", ".gltf", ".obj",
	".csv", ".po", ".translation",
	".ogv", ".theme",
}

// StandardResourceExtensions returns a copy of the shared list of standard
// Godot resource extensions, lower-cased and with their leading dots.
func StandardResourceExtensions() []string {
	extensions := make([]string, len(standardResourceExtensions))
	copy(extensions, standardResourceExtensions)
	return extensions
}

// ExportFile is one regular file Godot's editor scan can reach.
type ExportFile struct {
	// Path is the logical, slash-separated, project-relative path. A file
	// reached through two directory links is two entries with two paths,
	// because Godot packs it twice.
	Path string
	// Size is the file's size in bytes when the walk met it.
	Size int64
}

// ExportInventory is the metadata-only view of a project that the export audit
// reads: every file the editor's scan can reach, with its size and nothing
// else. No file is opened to build it, because the files this audit exists to
// find are large compiler artifacts and decoding them answers no question it
// asks. ContentDigest is the one place a candidate's bytes are read.
//
// It is a separate discovery path rather than another Config option because it
// disagrees with Load about the universe on purpose. Load honors neither
// .gdignore nor a nested project.godot, and its callers filter by .gdkitignore
// and their own exclusions; the editor's scan is decided by the first two and
// knows nothing of the others, and an audit of what a pack holds has to see
// what the editor sees.
type ExportInventory struct {
	// Files is sorted by Path.
	Files []ExportFile
	// Manifest and Presets are the bytes of project.godot and
	// export_presets.cfg.
	Manifest []byte
	Presets  []byte

	root        string
	walk        *symlinkWalk
	directories map[string]struct{}
	evidence    map[string]fs.FileInfo
	// documents is the evidence for the manifest and the presets file, which
	// are read whole before the walk and so can go stale during it.
	documents map[string]fs.FileInfo
	hooks     loaderHooks
}

// LoadExportInventory walks the project the way Godot's editor scan does and
// returns what it found.
//
// A directory whose name starts with a dot is not entered, nor is one holding
// a .gdignore marker or a project.godot of its own, nor the visible project
// data directory of a project that turned the hidden one off. Directory symlinks are
// followed under the same read-only mount policy as Load's
// FollowDirectorySymlinks, including targets outside the root, so an addon
// mounted at two logical paths is inventoried at both. A symlink proven to
// name a file, and any special node, is skipped without being opened.
// Everything else fails closed: a broken link, a directory cycle, or an
// unreadable directory is an error naming its logical path.
func LoadExportInventory(root string) (*ExportInventory, error) {
	return loadExportInventory(root, loaderHooks{})
}

func loadExportInventory(root string, hooks loaderHooks) (*ExportInventory, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve project root: %w", err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return nil, fmt.Errorf("project root: %w", err)
	}
	if !info.IsDir() {
		return nil, errors.New("project root: not a directory")
	}
	inventory := &ExportInventory{
		root:        absolute,
		directories: map[string]struct{}{".": {}},
		evidence:    make(map[string]fs.FileInfo),
		hooks:       hooks,
	}
	inventory.documents = make(map[string]fs.FileInfo, 2)
	if inventory.Manifest, err = inventory.readDocument(ManifestFileName); err != nil {
		return nil, err
	}
	if inventory.Presets, err = inventory.readDocument(PresetsFileName); err != nil {
		return nil, err
	}
	dataDirectory, err := visibleDataDirectory(inventory.Manifest)
	if err != nil {
		return nil, err
	}
	skipped := func(logical string) bool {
		return hiddenName(logical) || (dataDirectory != "" && logical == dataDirectory)
	}
	visit := func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, relErr := filepath.Rel(absolute, name)
		if relErr != nil {
			return relErr
		}
		relative = filepath.ToSlash(relative)
		if relative == "." {
			return nil
		}
		if entry.IsDir() {
			if skipped(relative) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		entryInfo, infoErr := entry.Info()
		if infoErr != nil {
			return fmt.Errorf("stat %s: %w", relative, infoErr)
		}
		if !entryInfo.Mode().IsRegular() {
			return fmt.Errorf("stat %s: changed during the scan", relative)
		}
		inventory.Files = append(inventory.Files, ExportFile{Path: relative, Size: entryInfo.Size()})
		inventory.evidence[relative] = entryInfo
		return nil
	}
	inventory.walk = &symlinkWalk{
		root:   absolute,
		visit:  visit,
		prunes: skipped,
		hooks:  hooks,
		skipsListing: func(directory, logical string, entries []fs.DirEntry) (bool, error) {
			if logical == "." {
				return false, nil
			}
			for _, entry := range entries {
				if entry.Name() != ignoreMarkerFileName && entry.Name() != ManifestFileName {
					continue
				}
				marks, err := markerExists(directory, logical, entry)
				if err != nil || marks {
					return marks, err
				}
			}
			inventory.directories[logical] = struct{}{}
			return false, nil
		},
	}
	if err := inventory.walk.walkRoot(absolute, "."); err != nil {
		return nil, err
	}
	sort.Slice(inventory.Files, func(i, j int) bool { return inventory.Files[i].Path < inventory.Files[j].Path })
	return inventory, nil
}

// hiddenName reports whether the last component of a logical path starts with
// a dot, which is how Godot's scan decides a directory is hidden.
func hiddenName(logical string) bool {
	return strings.HasPrefix(path.Base(logical), ".")
}

// markerExists reports whether a directory entry named like one of Godot's
// skip markers is one. Godot asks whether a file exists at the path, which
// follows a link and is true only for a regular file, so a name alone settles
// nothing: a link has to be resolved, and one that cannot be is an error
// rather than a guess, because guessing it present would hide a whole subtree
// from the audit and guessing it absent would audit one Godot may skip.
func markerExists(directory, logical string, entry fs.DirEntry) (bool, error) {
	if entry.Type().IsRegular() {
		return true, nil
	}
	if entry.Type()&fs.ModeSymlink == 0 {
		return false, nil
	}
	target, err := os.Stat(filepath.Join(directory, entry.Name()))
	if err != nil {
		return false, fmt.Errorf("resolve symlink %s/%s: %w", logical, entry.Name(), pathless(err))
	}
	return target.Mode().IsRegular(), nil
}

// visibleDataDirectory returns the root-relative directory Godot keeps its
// project data in when that directory is not the hidden .godot, or "" when it
// is. The editor never scans its own data directory, and the visible spelling
// carries no dot for the hidden-directory rule to catch.
func visibleDataDirectory(manifest []byte) (string, error) {
	file, err := configfile.ParseFile(ManifestFileName, manifest)
	if err != nil {
		return "", failure.WrapPath(failure.ProjectLoad, ManifestFileName,
			fmt.Errorf("parse %s: %w", ManifestFileName, err))
	}
	// Godot names a setting by its section and key joined with a slash, and a
	// key written before any section is already the full name, so the same
	// setting has more than one spelling in the file.
	const setting = "application/config/use_hidden_project_data_directory"
	visible := false
	read := func(prefix string, statements []configast.Statement) {
		for _, statement := range statements {
			assignment, ok := statement.(*configast.Assignment)
			if !ok || prefix+assignment.Key != setting {
				continue
			}
			literal, isBool := assignment.Value.(*configast.BoolLiteral)
			visible = isBool && !literal.Value
		}
	}
	read("", file.Preamble)
	for _, section := range file.Sections {
		if section != nil {
			read(section.Name+"/", section.Statements)
		}
	}
	if visible {
		return "godot", nil
	}
	return "", nil
}

func (i *ExportInventory) readDocument(name string) ([]byte, error) {
	data, info, err := readDiscoveredFile(filepath.Join(i.root, name))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, pathless(err))
	}
	i.documents[name] = info
	return data, nil
}

// pathless strips the host path an os error carries, so only the logical path
// the caller names can reach a message.
func pathless(err error) error {
	var pathError *fs.PathError
	if errors.As(err, &pathError) {
		return pathError.Err
	}
	return err
}

// HasDirectory reports whether the scan entered the directory at this logical
// path.
func (i *ExportInventory) HasDirectory(logical string) bool {
	_, ok := i.directories[logical]
	return ok
}

// HasFile reports whether the scan found a regular file at this logical path.
func (i *ExportInventory) HasFile(logical string) bool {
	index := sort.Search(len(i.Files), func(n int) bool { return i.Files[n].Path >= logical })
	return index < len(i.Files) && i.Files[index].Path == logical
}

// ContentDigest reads one inventoried file through and returns the SHA-256 of
// its bytes. The read is streamed, so memory does not grow with the file.
//
// The file must still be the object the walk met and still be the size it
// recorded, both before the first byte is read and after the last. A file
// replaced, truncated, or appended to in between is an error rather than a
// digest of something the report's byte counts do not describe.
func (i *ExportInventory) ContentDigest(logical string) ([sha256.Size]byte, error) {
	var digest [sha256.Size]byte
	recorded, ok := i.evidence[logical]
	if !ok {
		return digest, fmt.Errorf("read %s: not an inventoried file", logical)
	}
	if i.hooks.beforeFileRead != nil {
		i.hooks.beforeFileRead(logical)
	}
	absolute := filepath.Join(i.root, filepath.FromSlash(logical))
	if err := unchangedLeaf(absolute, logical, recorded); err != nil {
		return digest, err
	}
	handle, err := os.Open(absolute)
	if err != nil {
		return digest, fmt.Errorf("read %s: %w", logical, pathless(err))
	}
	defer handle.Close()
	opened, err := handle.Stat()
	if err != nil {
		return digest, fmt.Errorf("read %s: %w", logical, pathless(err))
	}
	if !sameEvidence(recorded, opened) {
		return digest, fmt.Errorf("read %s: changed during the scan", logical)
	}
	hash := sha256.New()
	// One byte past the recorded size is enough to notice growth without
	// following a file that is being appended to for as long as it grows.
	read, err := io.Copy(hash, io.LimitReader(handle, recorded.Size()+1))
	if err != nil {
		return digest, fmt.Errorf("read %s: %w", logical, pathless(err))
	}
	closing, err := handle.Stat()
	if err != nil {
		return digest, fmt.Errorf("read %s: %w", logical, pathless(err))
	}
	if read != recorded.Size() || !sameEvidence(recorded, closing) {
		return digest, fmt.Errorf("read %s: changed during the scan", logical)
	}
	copy(digest[:], hash.Sum(nil))
	return digest, nil
}

// unchangedLeaf checks the path itself, without following it and before
// anything opens it. Opening first would follow a link put in the file's place
// — which the walk would have skipped, yet which passes every later comparison
// when it names the original file — and would block forever on a FIFO with no
// writer.
func unchangedLeaf(absolute, logical string, recorded fs.FileInfo) error {
	current, err := os.Lstat(absolute)
	if err != nil {
		return fmt.Errorf("read %s: %w", logical, pathless(err))
	}
	if !sameEvidence(recorded, current) {
		return fmt.Errorf("read %s: changed during the scan", logical)
	}
	return nil
}

func sameEvidence(recorded, current fs.FileInfo) bool {
	return current.Mode().IsRegular() &&
		os.SameFile(recorded, current) &&
		current.Size() == recorded.Size() &&
		current.ModTime().Equal(recorded.ModTime())
}

// VerifyFile proves an inventoried file can still be opened for reading and is
// still the object, size, and modification time the walk recorded, without
// reading it. A report states that a preset would pack these bytes; a file
// that cannot be read, or is no longer the one that was measured, is one the
// report cannot speak for.
func (i *ExportInventory) VerifyFile(logical string) error {
	recorded, ok := i.evidence[logical]
	if !ok {
		return fmt.Errorf("read %s: not an inventoried file", logical)
	}
	return verifyEvidence(filepath.Join(i.root, filepath.FromSlash(logical)), logical, recorded)
}

func verifyEvidence(absolute, logical string, recorded fs.FileInfo) error {
	if err := unchangedLeaf(absolute, logical, recorded); err != nil {
		return err
	}
	handle, err := os.Open(absolute)
	if err != nil {
		return fmt.Errorf("read %s: %w", logical, pathless(err))
	}
	defer handle.Close()
	opened, err := handle.Stat()
	if err != nil {
		return fmt.Errorf("read %s: %w", logical, pathless(err))
	}
	if !sameEvidence(recorded, opened) {
		return fmt.Errorf("read %s: changed during the scan", logical)
	}
	return nil
}

// Verify re-checks the manifest, the presets file, and every followed mount,
// and must pass before anything derived from the inventory is published. See
// symlinkWalk.verifyMounts.
func (i *ExportInventory) Verify() error {
	for _, name := range []string{ManifestFileName, PresetsFileName} {
		if recorded, ok := i.documents[name]; ok {
			if err := verifyEvidence(filepath.Join(i.root, name), name, recorded); err != nil {
				return err
			}
		}
	}
	if i.walk == nil {
		return nil
	}
	return i.walk.verifyMounts(i.root)
}
