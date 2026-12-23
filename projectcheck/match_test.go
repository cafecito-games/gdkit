package projectcheck

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFiltersMatchTheWayGodotDoes(t *testing.T) {
	tests := []struct {
		name    string
		list    string
		path    string
		matches bool
	}{
		{"star crosses slashes", "addons/*", "addons/a/b/c.json", true},
		{"double star is two stars", "addons/**/Modules/*.swiftmodule/*.abi.json", "addons/E/E.framework/Modules/E.swiftmodule/x.abi.json", true},
		{"double star still needs both slashes", "addons/**/Modules/*", "addons/Modules/x.json", false},
		{"case is ignored", "ADDONS/*.JSON", "addons/Data.json", true},
		{"prefix is optional", "res://content/*", "content/runtime.json", true},
		{"prefix in any case", "RES://content/*", "content/runtime.json", true},
		{"whitespace is trimmed", "  tests/* ,\tlocal.cfg ", "local.cfg", true},
		{"empty entries are dropped", ",, ,", "anything", false},
		{"empty list", "", "anything", false},
		{"question mark is one character", "data?.json", "data1.json", true},
		{"question mark is not zero characters", "data?.json", "data.json", false},
		{"question mark is not a dot", "runtime?json", "runtime.json", false},
		{"question mark may be a slash", "a?b.json", "a/b.json", true},
		{"whole path must match", "content", "content/runtime.json", false},
		{"bare name matches only at the root", "local.cfg", "sub/local.cfg", false},
		{"trailing stars match nothing", "local.cfg**", "local.cfg", true},
		{"backtracks past a false start", "*a*b", "xaxbxab", true},
		{"non-ASCII folds", "ÉCRAN/*", "écran/titre.png", true},
		{"later pattern matches", "x/*, content/*", "content/runtime.json", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.matches, compileFilters(test.list).matches(test.path))
		})
	}
}

func TestSwiftABIPathReadsComponents(t *testing.T) {
	assert.True(t, swiftABIPath("addons/E/E.framework/Modules/E.swiftmodule/arm64-apple-macos.abi.json"))
	assert.True(t, swiftABIPath("Modules/E.swiftmodule/x.abi.json"))
	for _, path := range []string{
		"addons/E/x.abi.json",
		"addons/E/Modules/x.abi.json",
		"addons/E/modules/E.swiftmodule/x.abi.json",
		"addons/E/Modules/E.swiftmodule/nested/x.abi.json",
		"addons/E/Modules/E.swiftmodule/x.json",
		"addons/E/Modules/.swiftmodule/x.abi.json",
		"addons/E/Modules/E.swiftmodule/.abi.json",
		"addons/E/NotModules/E.swiftmodule/x.abi.json",
	} {
		assert.False(t, swiftABIPath(path), path)
	}
}
