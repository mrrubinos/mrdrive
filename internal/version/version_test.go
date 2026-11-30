package version

import (
	"runtime/debug"
	"testing"
)

func TestFormat(t *testing.T) {
	t.Parallel()
	rclone := &debug.Module{Path: "github.com/rclone/rclone", Version: "v1.76.0"}
	tests := []struct {
		name    string
		release string
		info    *debug.BuildInfo
		want    string
	}{
		{
			name:    "release set at link time",
			release: "v0.1.0",
			info:    &debug.BuildInfo{GoVersion: "go1.26.0", Main: debug.Module{Version: "(devel)"}},
			want:    "mrdrive v0.1.0 go1.26.0",
		},
		{
			name: "go install of a tag",
			info: &debug.BuildInfo{GoVersion: "go1.26.0", Main: debug.Module{Version: "v0.2.0"}},
			want: "mrdrive v0.2.0 go1.26.0",
		},
		{
			name: "checkout with local changes",
			info: &debug.BuildInfo{
				GoVersion: "go1.26.0",
				Main:      debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "39e1c03aa1b2c3d4e5f6"},
					{Key: "vcs.modified", Value: "true"},
				},
			},
			want: "mrdrive devel-39e1c03aa1b2-dirty go1.26.0",
		},
		{
			name: "no build information",
			want: "mrdrive devel",
		},
		{
			name:    "embedded rclone",
			release: "v0.1.0",
			info:    &debug.BuildInfo{GoVersion: "go1.26.0", Deps: []*debug.Module{rclone}},
			want:    "mrdrive v0.1.0 go1.26.0 rclone v1.76.0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := format("mrdrive", tt.release, tt.info); got != tt.want {
				t.Errorf("format = %q, want %q", got, tt.want)
			}
		})
	}
}
