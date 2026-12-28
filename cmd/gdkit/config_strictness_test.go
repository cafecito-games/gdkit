package main

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Every configuration file goes through one strict decoder, so a document that
// could be read two ways fails the run whichever tool owns it.
func TestEveryConfigRejectsAnAmbiguousDocument(t *testing.T) {
	files := []struct {
		path    string
		command []string
	}{
		{".gdkit/architecture.json", []string{"arch", "check"}},
		{".gdkit/lint.json", []string{"lint", "check"}},
		{".gdkit/format.json", []string{"format", "check"}},
		{".gdkit/license.json", []string{"license", "check"}},
		{".gdkit/generate.json", []string{"gen", "check"}},
		{".gdkit/assets.json", []string{"assets", "check"}},
		{".gdkit/project.json", []string{"project", "check"}},
	}
	documents := []struct {
		name     string
		contents string
		message  string
	}{
		{"repeated key", `{"version": 1, "version": 1}`, `key "version" appears more than once`},
		{"trailing content", `{"version": 1} {}`, "after top-level value"},
	}
	for _, file := range files {
		for _, document := range documents {
			t.Run(file.path+" "+document.name, func(t *testing.T) {
				root := t.TempDir()
				writeCLIFile(t, root, "project.godot", "config_version=5\n")
				writeCLIFile(t, root, "player.gd", "extends Node\n")
				writeCLIFile(t, root, file.path, document.contents)
				body := runFailure(t, append(append([]string{}, file.command...), "--format", "json", root)...)
				assert.Equal(t, "config.parse", body.Kind)
				assert.Contains(t, body.Message, document.message)
			})
		}
	}
}

func TestAllowlistRejectsARepeatedKeyAndKeepsUnknownOnes(t *testing.T) {
	root := t.TempDir()
	writeCLIFile(t, root, "features/a/domain/a.gd", "class_name A\n")
	writeCLIFile(t, root, ".gdkit/allowlist.json", `{"version": 1, "version": 1}`)
	body := runFailure(t, "arch", "check", "--format", "json", root)
	assert.Contains(t, body.Message, `key "version" appears more than once`)

	writeCLIFile(t, root, ".gdkit/allowlist.json", `{"version": 1, "note": "kept"}`)
	var stdout, stderr bytes.Buffer
	assert.Equal(t, 0, run([]string{"arch", "check", root}, &stdout, &stderr), stdout.String()+stderr.String())
}
