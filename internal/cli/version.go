package cli

import (
	"regexp"
	"runtime/debug"
	"strings"
)

// version is set at build time by CI and the release:
//
//	go build -ldflags "-X github.com/esistegalaber/build-bruh-cli/internal/cli.version=1.2.3" ./cmd/bruh
var version string

// devVersion is what a local build without -ldflags prints.
const devVersion = "dev"

// pseudoVersion matches the timestamp-and-commit suffix of a Go pseudo-version
// (v0.0.0-20261129101500-abcdef123456 and its variants), which a local go build stamps from VCS.
var pseudoVersion = regexp.MustCompile(`\d{14}-[0-9a-f]{12}$`)

// Version returns the version bruh was built as.
func Version() string {
	info, ok := debug.ReadBuildInfo()
	return resolveVersion(version, info, ok)
}

// resolveVersion prefers the version set by -ldflags, then the module version Go embeds for
// go install ...@vX.Y.Z, and falls back to "dev" for local builds.
func resolveVersion(ldflagsVersion string, info *debug.BuildInfo, ok bool) string {
	if ldflagsVersion != "" {
		return ldflagsVersion
	}
	if !ok || info == nil {
		return devVersion
	}
	v := info.Main.Version
	if v == "" || v == "(devel)" || strings.Contains(v, "+") || pseudoVersion.MatchString(v) {
		return devVersion
	}
	return v
}
