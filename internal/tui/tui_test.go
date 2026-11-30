//go:build linux

package tui

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mrrubinos/mrdrive/internal/status"
)

var escapes = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

func plain(frame string) []string {
	return strings.Split(escapes.ReplaceAllString(frame, ""), "\r\n")
}

var now = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func sample() status.Snapshot {
	return status.Snapshot{
		PID:     4242,
		Updated: now.Add(-2 * time.Second),
		Folders: []status.Folder{
			{
				Name: "documents", Local: "/home/me/Documents", Remote: "gdrive:Documents",
				State: status.Idle, Since: now.Add(-3 * time.Minute), LastSync: now.Add(-3 * time.Minute),
				Files: 2041, Size: 1_834_000_000, Conflicts: []string{"notes.md.conflict1", "plan.txt.conflict1"},
				LastChange: &status.Change{At: now.Add(-3 * time.Minute), Seconds: 4.2, UploadedFiles: 3, UploadedBytes: 12_400_000, Deleted: 1},
				FullSyncAt: now.Add(28 * time.Minute),
				LocalFree:  212_000_000_000, LocalTotal: 1_000_000_000_000,
				RemoteUsed: 1_400_000_000_000, RemoteTotal: 5_000_000_000_000,
			},
			{
				Name: "photos", Local: "/home/me/Pictures", Remote: "gdrive:Photos",
				State: status.Syncing, Since: now.Add(-4 * time.Second), LastSync: now.Add(-90 * time.Minute),
				Files: 18220, Size: 96_000_000_000,
				Progress: &status.Progress{Bytes: 380_000_000, TotalBytes: 920_000_000, Speed: 8_100_000, Transferring: []string{"2025/IMG_2231.jpg"}},
			},
			{
				Name: "work", Local: "/home/me/work", Remote: "work:Shared",
				State: status.Failed, Since: now.Add(-10 * time.Second),
				Message: "bisync work: dial tcp: lookup www.googleapis.com:\nno such host",
				RetryAt: now.Add(42 * time.Second),
			},
		},
	}
}

func TestParseKeys(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want []key
	}{
		{"\x1b[A\x1b[B", []key{keyUp, keyDown}},
		{"\x1bOA\x1bOB", []key{keyUp, keyDown}},
		{"kj", []key{keyUp, keyDown}},
		{"s\ra", []key{keySync, keySync, keySyncAll}},
		{"q", []key{keyQuit}},
		{"\x03", []key{keyQuit}},
		{"\x1b", []key{keyQuit}},
		{"x\x1b[C", nil},
	}
	for _, c := range cases {
		if got := parseKeys([]byte(c.in)); !slices.Equal(got, c.want) {
			t.Errorf("parseKeys(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestPress(t *testing.T) {
	t.Parallel()
	var m model
	if got := m.press(keySync); got != nil {
		t.Errorf("sync without a snapshot = %q, want nothing", got)
	}
	m.setSnapshot(sample())
	m.press(keyUp)
	if m.selected != 0 {
		t.Errorf("selected after up at the top = %d, want 0", m.selected)
	}
	for range 5 {
		m.press(keyDown)
	}
	if m.selected != 2 {
		t.Errorf("selected after down past the end = %d, want 2", m.selected)
	}
	if got := m.press(keySync); !slices.Equal(got, []string{"work"}) {
		t.Errorf("sync = %q, want [work]", got)
	}
	if got := m.press(keySyncAll); got == nil || len(got) != 0 {
		t.Errorf("sync all = %#v, want an empty slice", got)
	}

	short := sample()
	short.Folders = short.Folders[:1]
	m.setSnapshot(short)
	if m.selected != 0 {
		t.Errorf("selected after the folder list shrank = %d, want 0", m.selected)
	}
}

func TestTriggeredNotice(t *testing.T) {
	t.Parallel()
	var m model
	m.triggered([]string{"docs"}, nil)
	if m.notice != "sync requested: docs" || m.noticeErr {
		t.Errorf("notice = %q, %v", m.notice, m.noticeErr)
	}
	m.triggered([]string{}, errString("no mrdrive daemon is running"))
	if m.notice != "sync all folders: no mrdrive daemon is running" || !m.noticeErr {
		t.Errorf("notice = %q, %v", m.notice, m.noticeErr)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestRenderFrame(t *testing.T) {
	t.Parallel()
	m := model{width: 100, height: 16, alive: true, frame: 2}
	m.setSnapshot(sample())
	m.press(keyDown)
	m.triggered([]string{"photos"}, nil)
	got := plain(m.render(now))
	want := []string{
		" mrdrive   ● running  pid 4242                                                        updated 2s ago",
		" ───────────────────────────────────────────────────────────────────────────────────────────────────",
		"   FOLDER     STATE               FILES     SIZE  LAST SYNC  NEXT",
		"   documents  ● idle        !2     2041   1.8 GB  3m ago     full in 28m",
		" ▸ photos     ⠹ syncing           18220  96.0 GB  1h ago     now",
		"   work       ● failed                -        -  never      retry in 42s",
		"",
		" ── photos ─────────────────────────────────────────────────────────────────────────────────────────",
		"   syncing    ████████░░░░░░░░░░░░  41%   380 MB / 920 MB   8.1 MB/s   2025/IMG_2231.jpg",
		"   path       /home/me/Pictures",
		"   remote     gdrive:Photos",
		"   changed    nothing yet",
		"",
		"",
		" ───────────────────────────────────────────────────────────────────────────────────────────────────",
		" ↑↓ select   s sync   a sync all   q quit                                     sync requested: photos",
	}
	if !slices.Equal(got, want) {
		t.Errorf("frame =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRenderColor(t *testing.T) {
	t.Parallel()
	m := model{width: 80, height: 10, alive: true}
	m.setSnapshot(sample())
	if frame := m.render(now); strings.Contains(frame, "\x1b[32m") {
		t.Errorf("frame without color has a color code: %q", frame)
	}
	m.color = true
	if frame := m.render(now); !strings.Contains(frame, "\x1b[32m") {
		t.Errorf("frame with color has no green: %q", frame)
	}
}

func TestHeaderDaemonState(t *testing.T) {
	t.Parallel()
	stopped := sample()
	for i := range stopped.Folders {
		stopped.Folders[i].State = status.Stopped
	}
	cases := []struct {
		name  string
		snap  *status.Snapshot
		alive bool
		want  string
	}{
		{"no status", nil, false, "○ no status"},
		{"stopped", &stopped, false, "○ stopped"},
		{"running", ptr(sample()), true, "● running  pid 4242"},
		{"crashed", ptr(sample()), false, "● not running  pid 4242 exited without a stop"},
	}
	for _, c := range cases {
		m := model{width: 100, height: 6, alive: c.alive}
		if c.snap != nil {
			m.setSnapshot(*c.snap)
		}
		if header := plain(m.render(now))[0]; !strings.Contains(header, c.want) {
			t.Errorf("%s: header = %q, want %q in it", c.name, header, c.want)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestAgo(t *testing.T) {
	t.Parallel()
	cases := map[time.Duration]string{
		0:                "0s",
		59 * time.Second: "59s",
		61 * time.Second: "1m",
		3 * time.Hour:    "3h",
		47 * time.Hour:   "47h",
		72 * time.Hour:   "3d",
		-5 * time.Second: "0s",
	}
	for d, want := range cases {
		if got := ago(now, now.Add(-d)); got != want {
			t.Errorf("ago(%v) = %q, want %q", d, got, want)
		}
	}
	if got := ago(now, time.Time{}); got != "never" {
		t.Errorf("ago(zero) = %q, want never", got)
	}
}

func TestDetailPanels(t *testing.T) {
	t.Parallel()
	cases := []struct {
		selected int
		want     []string
	}{
		{0, []string{
			" ── documents ──────────────────────────────────────────────────────────────────────────────────────",
			"   path       /home/me/Documents",
			"   remote     gdrive:Documents",
			"   changed    3m ago   ↑ 3 files 12.4 MB   ↓ none   del 1   in 4.2s",
			"   disk       212 GB free of 1.0 TB",
			"   quota      1.4 TB used of 5.0 TB",
			"   conflicts  notes.md.conflict1, plan.txt.conflict1",
		}},
		{2, []string{
			" ── work ───────────────────────────────────────────────────────────────────────────────────────────",
			"   path       /home/me/work",
			"   remote     work:Shared",
			"   changed    nothing yet",
			"   error      bisync work: dial tcp: lookup www.googleapis.com: no such host",
		}},
	}
	for _, c := range cases {
		m := model{width: 100, height: 14, selected: c.selected}
		m.setSnapshot(sample())
		f, _ := m.current()
		var got []string
		for _, l := range m.detail(now, f) {
			got = append(got, plain(m.line(l))...)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("panel %d =\n%s\nwant\n%s", c.selected, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
}

func TestHumanBytes(t *testing.T) {
	t.Parallel()
	cases := map[int64]string{
		0: "0 B", 999: "999 B", 1000: "1.0 kB", 12_400_000: "12.4 MB",
		212_000_000_000: "212 GB", 1_400_000_000_000: "1.4 TB",
	}
	for n, want := range cases {
		if got := humanBytes(n); got != want {
			t.Errorf("humanBytes(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestNext(t *testing.T) {
	t.Parallel()
	cases := []struct {
		f    status.Folder
		want string
	}{
		{status.Folder{State: status.Syncing, FullSyncAt: now.Add(time.Hour)}, "now"},
		{status.Folder{State: status.Stopped, FullSyncAt: now.Add(time.Hour)}, ""},
		{status.Folder{State: status.Idle, PendingSince: now.Add(-3 * time.Second), FullSyncAt: now.Add(time.Hour)}, "pending 3s"},
		{status.Folder{State: status.Failed, RetryAt: now.Add(42 * time.Second), FullSyncAt: now.Add(time.Hour)}, "retry in 42s"},
		{status.Folder{State: status.Idle, FullSyncAt: now.Add(28 * time.Minute)}, "full in 28m"},
	}
	for _, c := range cases {
		if got := next(now, c.f); got != c.want {
			t.Errorf("next(%+v) = %q, want %q", c.f, got, c.want)
		}
	}
}

func TestEmptyProgressHidden(t *testing.T) {
	t.Parallel()
	snap := sample()
	snap.Folders[1].Progress = &status.Progress{}
	m := model{width: 100, height: 16, selected: 1}
	m.setSnapshot(snap)
	f, _ := m.current()
	for _, l := range m.detail(now, f) {
		if line := plain(m.line(l))[0]; strings.Contains(line, "/s") {
			t.Errorf("detail shows an empty progress line: %q", line)
		}
	}
}
