package projectcheck

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/cafecito-games/gdparser/configfile"
	configast "github.com/cafecito-games/gdparser/configfile/ast"

	"github.com/cafecito-games/gdkit/internal/failure"
	"github.com/cafecito-games/gdkit/project"
)

// exportAllResources is the one export mode whose contents can be read off the
// file tree. Every other mode packs what a set of scenes or resources depends
// on, which is a dependency resolution this audit does not perform.
const exportAllResources = "all_resources"

// preset is one [preset.N] section, reduced to what selects files.
type preset struct {
	index    int
	name     string
	platform string
	mode     string
	include  filters
	exclude  filters
}

// parseDocument parses a Godot ConfigFile and rejects a repeated section or a
// repeated key within one. Godot keeps the last of each and the map conversion
// every other reader uses merges them silently, so a document that says two
// things about one preset would otherwise be audited as whichever came last.
func parseDocument(name string, source []byte) (*configast.File, error) {
	file, err := configfile.ParseFile(name, source)
	if err != nil {
		return nil, failure.WrapPath(failure.ProjectLoad, name, fmt.Errorf("parse %s: %w", name, err))
	}
	if key, repeated := repeatedKey(file.Preamble); repeated {
		return nil, failure.WrapKey(failure.ProjectLoad, name, key,
			fmt.Errorf("%s: key %q is assigned more than once", name, key))
	}
	sections := make(map[string]struct{}, len(file.Sections))
	for _, section := range file.Sections {
		if section == nil {
			continue
		}
		if _, seen := sections[section.Name]; seen {
			return nil, failure.WrapKey(failure.ProjectLoad, name, section.Name,
				fmt.Errorf("%s: section [%s] appears more than once", name, section.Name))
		}
		sections[section.Name] = struct{}{}
		if key, repeated := repeatedKey(section.Statements); repeated {
			qualified := section.Name + "." + key
			return nil, failure.WrapKey(failure.ProjectLoad, name, qualified,
				fmt.Errorf("%s: key %q is assigned more than once in [%s]", name, key, section.Name))
		}
	}
	return file, nil
}

func repeatedKey(statements []configast.Statement) (string, bool) {
	seen := make(map[string]struct{}, len(statements))
	for _, statement := range statements {
		assignment, ok := statement.(*configast.Assignment)
		if !ok {
			continue
		}
		if _, repeated := seen[assignment.Key]; repeated {
			return assignment.Key, true
		}
		seen[assignment.Key] = struct{}{}
	}
	return "", false
}

// parsePresets reads every [preset.N] header. Only those headers are read:
// [preset.N.options] holds platform settings that select no file.
func parsePresets(source []byte) ([]preset, error) {
	name := project.PresetsFileName
	file, err := parseDocument(name, source)
	if err != nil {
		return nil, err
	}
	byIndex := make(map[int]preset)
	for _, section := range file.Sections {
		if section == nil {
			continue
		}
		suffix, isPreset := strings.CutPrefix(section.Name, "preset.")
		if !isPreset || strings.Contains(suffix, ".") {
			continue
		}
		index, canonical := presetIndex(suffix)
		if !canonical {
			// Godot looks a preset up by the decimal spelling of its index, so
			// it would never find this section. Auditing it would describe a
			// preset the editor does not have; skipping it would hide one the
			// author believes exists.
			return nil, failure.WrapKey(failure.ProjectLoad, name, section.Name,
				fmt.Errorf("%s: section [%s] is not a preset index Godot reads", name, section.Name))
		}
		parsed, err := parsePreset(name, section, index)
		if err != nil {
			return nil, err
		}
		byIndex[index] = parsed
	}
	if len(byIndex) == 0 {
		return nil, failure.WrapPath(failure.ProjectLoad, name, fmt.Errorf("%s declares no export presets", name))
	}
	indexes := make([]int, 0, len(byIndex))
	for index := range byIndex {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	presets := make([]preset, 0, len(indexes))
	names := make(map[string]int, len(indexes))
	for position, index := range indexes {
		if index != position {
			// Godot stops at the first missing index, so every preset after a
			// gap is one the editor silently does not have.
			missing := "preset." + strconv.Itoa(position)
			return nil, failure.WrapKey(failure.ProjectLoad, name, missing,
				fmt.Errorf("%s: preset numbering has a gap: [%s] is missing but [preset.%d] exists", name, missing, index))
		}
		current := byIndex[index]
		if earlier, duplicate := names[current.name]; duplicate {
			return nil, failure.WrapKey(failure.ProjectLoad, name, "preset."+strconv.Itoa(index)+".name",
				fmt.Errorf("%s: [preset.%d] and [preset.%d] are both named %q", name, earlier, index, current.name))
		}
		names[current.name] = index
		presets = append(presets, current)
	}
	return presets, nil
}

// presetIndex accepts only the spelling Godot generates: decimal digits with
// no sign and no leading zero.
func presetIndex(text string) (int, bool) {
	if text == "" || (len(text) > 1 && text[0] == '0') {
		return 0, false
	}
	for _, character := range text {
		if character < '0' || character > '9' {
			return 0, false
		}
	}
	index, err := strconv.Atoi(text)
	return index, err == nil
}

func parsePreset(file string, section *configast.Section, index int) (preset, error) {
	parsed := preset{index: index}
	values := make(map[string]configast.Expression, len(section.Statements))
	for _, statement := range section.Statements {
		if assignment, ok := statement.(*configast.Assignment); ok {
			values[assignment.Key] = assignment.Value
		}
	}
	text := func(key string, required bool) (string, error) {
		qualified := section.Name + "." + key
		value, present := values[key]
		if !present {
			if required {
				return "", failure.WrapKey(failure.ProjectLoad, file, qualified,
					fmt.Errorf("%s: [%s] has no %s", file, section.Name, key))
			}
			return "", nil
		}
		literal, ok := value.(*configast.StringLiteral)
		if !ok {
			return "", failure.WrapKey(failure.ProjectLoad, file, qualified,
				fmt.Errorf("%s: %s in [%s] must be a string", file, key, section.Name))
		}
		return literal.Value, nil
	}
	var err error
	if parsed.name, err = text("name", true); err != nil {
		return preset{}, err
	}
	if parsed.name == "" {
		return preset{}, failure.WrapKey(failure.ProjectLoad, file, section.Name+".name",
			fmt.Errorf("%s: [%s] has an empty name", file, section.Name))
	}
	if parsed.platform, err = text("platform", false); err != nil {
		return preset{}, err
	}
	if parsed.mode, err = text("export_filter", true); err != nil {
		return preset{}, err
	}
	include, err := text("include_filter", false)
	if err != nil {
		return preset{}, err
	}
	exclude, err := text("exclude_filter", false)
	if err != nil {
		return preset{}, err
	}
	parsed.include, parsed.exclude = compileFilters(include), compileFilters(exclude)
	return parsed, nil
}

// checkManifest requires a manifest that parses and says each thing once. The
// audit reads no setting out of it; a project whose manifest Godot would load
// differently from how it reads is one whose export cannot be predicted.
func checkManifest(source []byte) error {
	if len(source) == 0 {
		return failure.WrapPath(failure.ProjectLoad, project.ManifestFileName,
			errors.New(project.ManifestFileName+" is empty"))
	}
	_, err := parseDocument(project.ManifestFileName, source)
	return err
}
