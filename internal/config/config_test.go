package config

import (
	"strings"
	"testing"
	"time"
)

const rclonePath = "/home/u/.config/mrdrive/rclone.conf"

func TestParseDefaults(t *testing.T) {
	t.Parallel()
	cfg, err := Parse([]byte(`{"folders":[{"name":"docs","local":"/home/u/Drive/","remote":"gdrive:Docs"}]}`), rclonePath)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.RcloneConfig != rclonePath {
		t.Errorf("RcloneConfig = %q, want %q", cfg.RcloneConfig, rclonePath)
	}
	if cfg.PollInterval != DefaultPollInterval || cfg.Debounce != DefaultDebounce ||
		cfg.FullSyncInterval != DefaultFullSyncInterval || cfg.RetryDelay != DefaultRetryDelay {
		t.Errorf("durations = %v %v %v %v, want the defaults", cfg.PollInterval, cfg.Debounce, cfg.FullSyncInterval, cfg.RetryDelay)
	}
	want := Folder{Name: "docs", Local: "/home/u/Drive", Remote: "gdrive:Docs", SkipGoogleDocs: true}
	if len(cfg.Folders) != 1 || cfg.Folders[0].Name != want.Name || cfg.Folders[0].Local != want.Local ||
		cfg.Folders[0].Remote != want.Remote || cfg.Folders[0].SkipGoogleDocs != want.SkipGoogleDocs {
		t.Errorf("Folders = %+v, want [%+v]", cfg.Folders, want)
	}
}

func TestParseOverrides(t *testing.T) {
	t.Parallel()
	cfg, err := Parse([]byte(`{
		"rcloneConfig": "/etc/rclone.conf",
		"pollInterval": "30s",
		"debounce": "2s",
		"fullSyncInterval": "1h",
		"retryDelay": "10s",
		"folders": [{"name": "a", "local": "/a", "remote": "r:", "exclude": ["*.tmp"], "skipGoogleDocs": false}]
	}`), rclonePath)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.RcloneConfig != "/etc/rclone.conf" || cfg.PollInterval != 30*time.Second || cfg.Debounce != 2*time.Second ||
		cfg.FullSyncInterval != time.Hour || cfg.RetryDelay != 10*time.Second {
		t.Errorf("cfg = %+v", cfg)
	}
	if f := cfg.Folders[0]; f.SkipGoogleDocs || len(f.Exclude) != 1 {
		t.Errorf("folder = %+v", f)
	}
}

func TestParseRejects(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		json string
		want string
	}{
		"unknown field":   {`{"folders":[],"extra":1}`, "unknown field"},
		"no folders":      {`{"folders":[]}`, "no folders"},
		"bad name":        {`{"folders":[{"name":"../x","local":"/a","remote":"r:"}]}`, "name"},
		"relative local":  {`{"folders":[{"name":"a","local":"a","remote":"r:"}]}`, "absolute"},
		"remote no colon": {`{"folders":[{"name":"a","local":"/a","remote":"r"}]}`, "<remote>:<path>"},
		"remote no name":  {`{"folders":[{"name":"a","local":"/a","remote":":x"}]}`, "<remote>:<path>"},
		"backend no name": {`{"folders":[{"name":"a","local":"/a","remote":"::x"}]}`, "<remote>:<path>"},
		"backend no path": {`{"folders":[{"name":"a","local":"/a","remote":":drive"}]}`, "<remote>:<path>"},
		"empty exclude":   {`{"folders":[{"name":"a","local":"/a","remote":"r:","exclude":[" "]}]}`, "exclude"},
		"newline exclude": {`{"folders":[{"name":"a","local":"/a","remote":"r:","exclude":["a\nb"]}]}`, "exclude"},
		"duplicate name": {
			`{"folders":[{"name":"a","local":"/a","remote":"r:"},{"name":"a","local":"/b","remote":"r:"}]}`,
			"duplicate",
		},
		"duplicate local": {
			`{"folders":[{"name":"a","local":"/a","remote":"r:"},{"name":"b","local":"/a/","remote":"r:"}]}`,
			"already used",
		},
		"bad duration":     {`{"pollInterval":"soon","folders":[{"name":"a","local":"/a","remote":"r:"}]}`, "pollInterval"},
		"zero duration":    {`{"debounce":"0s","folders":[{"name":"a","local":"/a","remote":"r:"}]}`, "not positive"},
		"relative rclone":  {`{"rcloneConfig":"rclone.conf","folders":[{"name":"a","local":"/a","remote":"r:"}]}`, "rcloneConfig"},
		"trailing garbage": {`{"folders":[{"name":"a","local":"/a","remote":"r:"}]`, "decode"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := Parse([]byte(tc.json), rclonePath)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Parse error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestSelect(t *testing.T) {
	t.Parallel()
	cfg := Config{Folders: []Folder{{Name: "a"}, {Name: "b"}}}
	all, err := cfg.Select(nil)
	if err != nil || len(all) != 2 {
		t.Fatalf("Select(nil) = %v, %v", all, err)
	}
	if _, err := Parse([]byte(`{"folders":[{"name":"a","local":"/a","remote":":local:/b"}]}`), rclonePath); err != nil {
		t.Errorf("Parse of an on-the-fly backend: %v", err)
	}
	one, err := cfg.Select([]FolderName{"b"})
	if err != nil || len(one) != 1 || one[0].Name != "b" {
		t.Fatalf("Select(b) = %v, %v", one, err)
	}
	if _, err := cfg.Select([]FolderName{"c"}); err == nil {
		t.Fatal("Select(c) succeeded, want an error")
	}
}

func TestDefaultPaths(t *testing.T) {
	t.Parallel()
	env := map[string]string{"HOME": "/home/u", "XDG_RUNTIME_DIR": "/run/user/1000", "XDG_STATE_HOME": "relative"}
	p, err := DefaultPaths(func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("DefaultPaths: %v", err)
	}
	want := Paths{
		Config:       "/home/u/.config/mrdrive/config.json",
		RcloneConfig: "/home/u/.config/mrdrive/rclone.conf",
		State:        "/home/u/.local/state/mrdrive",
		Socket:       "/run/user/1000/mrdrive.sock",
	}
	if p != want {
		t.Errorf("DefaultPaths = %+v, want %+v", p, want)
	}
	if got := p.Workdir("docs"); got != "/home/u/.local/state/mrdrive/bisync/docs" {
		t.Errorf("Workdir = %q", got)
	}
	if _, err := DefaultPaths(func(string) string { return "" }); err == nil {
		t.Error("DefaultPaths with an empty environment succeeded, want an error")
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"folders":[{"name":"a","local":"/a","remote":"r:"}]}`))
	f.Add([]byte(`{"pollInterval":"1m","folders":[{"name":"a","local":"/a","remote":"r:x","exclude":["*"]}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		cfg, err := Parse(data, rclonePath)
		if err != nil {
			return
		}
		if len(cfg.Folders) == 0 {
			t.Fatal("parsed config without folders")
		}
		for _, folder := range cfg.Folders {
			if !namePattern.MatchString(string(folder.Name)) {
				t.Fatalf("parsed invalid name %q", folder.Name)
			}
		}
	})
}
