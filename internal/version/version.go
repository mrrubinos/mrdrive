// Package version describes the build of the running binary.
package version

import (
	"runtime/debug"
	"strings"
)

// Release is the version of a release build. The build sets it with
// -ldflags "-X github.com/mrrubinos/mrdrive/internal/version.Release=v0.1.0".
var Release string

const rcloneModule = "github.com/rclone/rclone"

// String describes the binary name on one line: its version, the Go version,
// and the rclone version when the binary embeds rclone. The version is
// [Release] when set, else the module version from go install, else
// "devel" with the commit of the checkout.
func String(name string) string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return format(name, Release, nil)
	}
	return format(name, Release, info)
}

func format(name, release string, info *debug.BuildInfo) string {
	if info == nil {
		info = &debug.BuildInfo{}
	}
	parts := []string{name, binaryVersion(release, info)}
	if info.GoVersion != "" {
		parts = append(parts, info.GoVersion)
	}
	for _, dep := range info.Deps {
		if dep.Path == rcloneModule {
			parts = append(parts, "rclone", dep.Version)
		}
	}
	return strings.Join(parts, " ")
}

func binaryVersion(release string, info *debug.BuildInfo) string {
	if release != "" {
		return release
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	v := "devel"
	if rev := setting(info, "vcs.revision"); rev != "" {
		v += "-" + rev[:min(len(rev), 12)]
	}
	if setting(info, "vcs.modified") == "true" {
		v += "-dirty"
	}
	return v
}

func setting(info *debug.BuildInfo, key string) string {
	for _, s := range info.Settings {
		if s.Key == key {
			return s.Value
		}
	}
	return ""
}
