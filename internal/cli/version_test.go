package cli

import (
	"runtime/debug"
	"testing"
)

func TestResolveVersion(t *testing.T) {
	withMain := func(v string) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Path: "github.com/esistegalaber/build-bruh-cli", Version: v}}
	}
	tests := []struct {
		name     string
		ldflags  string
		info     *debug.BuildInfo
		ok       bool
		expected string
	}{
		{"ldflags wins", "1.2.3", withMain("v0.9.0"), true, "1.2.3"},
		{"go install @version", "", withMain("v1.4.0"), true, "v1.4.0"},
		{"go install @pre-release", "", withMain("v1.4.0-rc.1"), true, "v1.4.0-rc.1"},
		{"no build info", "", nil, false, "dev"},
		{"devel", "", withMain("(devel)"), true, "dev"},
		{"empty module version", "", withMain(""), true, "dev"},
		{"local build, no tag", "", withMain("v0.0.0-20261129101500-abcdef123456"), true, "dev"},
		{"local build after a tag", "", withMain("v1.4.1-0.20261129101500-abcdef123456"), true, "dev"},
		{"local build, dirty", "", withMain("v1.4.0+dirty"), true, "dev"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveVersion(tt.ldflags, tt.info, tt.ok); got != tt.expected {
				t.Errorf("got %q, want %q", got, tt.expected)
			}
		})
	}
}
