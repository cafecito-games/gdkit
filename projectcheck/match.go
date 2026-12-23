package projectcheck

import (
	"strings"
	"unicode"
)

// filters is one comma-separated Godot filter list, compiled.
//
// Godot's own splitting and matching are reproduced rather than approximated
// with the shared glob engine, because the two disagree where it matters: in a
// Godot filter "*" crosses a slash, "?" matches exactly one character that is
// not a dot, and the comparison ignores case. An exclusion that works in the
// editor has to work here and the reverse, or the audit and the export
// describe two different packs.
type filters [][]rune

// stripEdges is Godot's String::strip_edges: it removes leading and trailing
// characters up to and including the space, and nothing else. A non-breaking
// space pasted into a filter is therefore part of the pattern in the editor,
// where it makes the pattern match nothing, and it has to be part of it here
// or the audit would report an exclusion as working that the export ignores.
func stripEdges(value string) string {
	return strings.TrimFunc(value, func(character rune) bool { return character <= ' ' })
}

// compileFilters splits a filter list the way the editor does: on commas, with
// surrounding whitespace trimmed and empty entries dropped.
func compileFilters(list string) filters {
	var compiled filters
	for _, entry := range strings.Split(list, ",") {
		entry = stripEdges(entry)
		if entry == "" {
			continue
		}
		compiled = append(compiled, foldCase(entry))
	}
	return compiled
}

// matches reports whether any pattern matches the project-relative path,
// either as written or with its res:// prefix, which is the pair of spellings
// the editor tests so that both "res://addons/*" and "addons/*" work.
func (f filters) matches(logical string) bool {
	return f.first(logical) >= 0
}

// first returns the index of the first matching pattern, or -1.
func (f filters) first(logical string) int {
	if len(f) == 0 || logical == "" {
		return -1
	}
	bare := foldCase(logical)
	prefixed := append(foldCase("res://"), bare...)
	for index, pattern := range f {
		if wildcardMatch(pattern, prefixed) || wildcardMatch(pattern, bare) {
			return index
		}
	}
	return -1
}

func foldCase(value string) []rune {
	runes := []rune(value)
	for index, character := range runes {
		runes[index] = unicode.ToUpper(character)
	}
	return runes
}

// wildcardMatch is Godot's String::match over already case-folded text. It
// backtracks to the most recent "*" rather than recursing, which decides the
// same language without the exponential cost a pattern of many stars would
// have against a long path.
func wildcardMatch(pattern, text []rune) bool {
	patternIndex, textIndex := 0, 0
	star, resume := -1, 0
	for textIndex < len(text) {
		if patternIndex < len(pattern) {
			switch current := pattern[patternIndex]; {
			case current == '*':
				star, resume = patternIndex, textIndex
				patternIndex++
				continue
			case current == '?' && text[textIndex] != '.',
				current != '?' && current == text[textIndex]:
				patternIndex++
				textIndex++
				continue
			}
		}
		if star < 0 {
			return false
		}
		resume++
		patternIndex, textIndex = star+1, resume
	}
	for patternIndex < len(pattern) && pattern[patternIndex] == '*' {
		patternIndex++
	}
	return patternIndex == len(pattern)
}
