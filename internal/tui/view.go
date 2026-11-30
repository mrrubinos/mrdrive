//go:build linux

package tui

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mrrubinos/mrdrive/internal/status"
)

const (
	maxWidth     = 100
	indent       = "   "
	nameMinWidth = 6
	nameMaxWidth = 24
	stateWidth   = 14
	markWidth    = 4
	filesWidth   = 7
	sizeWidth    = 9
	lastWidth    = 10
	labelWidth   = 11
	barWidth     = 20
)

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type segment struct {
	text string
	sgr  []int
}

func seg(text string, sgr ...int) segment { return segment{text: text, sgr: sgr} }

const (
	sgrBold    = 1
	sgrDim     = 2
	sgrReverse = 7
	fgRed      = 31
	fgGreen    = 32
	fgYellow   = 33
	fgBlue     = 34
	fgCyan     = 36
	fgGray     = 90
)

// contentWidth is the width of the layout. On a wide terminal the layout
// stays at maxWidth, so that its parts line up.
func (m *model) contentWidth() int { return min(m.width, maxWidth) }

func (m *model) render(now time.Time) string {
	var lines [][]segment
	add := func(segs ...segment) { lines = append(lines, segs) }

	add(m.header(now)...)
	add(m.rule("")...)
	switch {
	case m.snap == nil && m.followErr != "":
		add(seg(indent+m.followErr, fgRed))
		add(seg(indent+"Start the server with: mrdrived watch", sgrDim))
	case m.snap == nil:
		add(seg(indent+"No status yet. Start the server with: mrdrived watch", sgrDim))
	default:
		var detail [][]segment
		if f, ok := m.current(); ok {
			detail = m.detail(now, f)
		}
		lines = append(lines, m.table(now, m.height-6-len(detail))...)
		if len(detail) > 0 {
			add()
			lines = append(lines, detail...)
		}
	}
	for len(lines) < m.height-2 {
		add()
	}
	if m.height > 2 && len(lines) > m.height-2 {
		lines = lines[:m.height-2]
	}
	add(m.rule("")...)
	add(m.footer()...)

	var b strings.Builder
	b.WriteString("\x1b[H")
	for i, l := range lines {
		if i > 0 {
			b.WriteString("\r\n")
		}
		b.WriteString(m.line(l))
		b.WriteString("\x1b[K")
	}
	b.WriteString("\x1b[J")
	return b.String()
}

func (m *model) header(now time.Time) []segment {
	left := []segment{seg(" mrdrive ", sgrBold, sgrReverse), seg("  ")}
	var right []segment
	switch {
	case m.snap == nil:
		left = append(left, seg("○ no status", fgGray))
	case stoppedAll(m.snap):
		left = append(left, seg("○ stopped", fgGray))
	case m.alive:
		left = append(left, seg("● running", fgGreen), seg("  pid "+strconv.Itoa(m.snap.PID), sgrDim))
	default:
		left = append(left, seg("● not running", fgRed), seg("  pid "+strconv.Itoa(m.snap.PID)+" exited without a stop", sgrDim))
	}
	if m.snap != nil {
		right = []segment{seg("updated "+ago(now, m.snap.Updated)+" ago", sgrDim)}
	}
	return spread(m.contentWidth(), left, right)
}

// rule is a horizontal line across the layout, with an optional title.
func (m *model) rule(title string) []segment {
	w := m.contentWidth() - 1
	if title == "" {
		return []segment{seg(" "+strings.Repeat("─", max(0, w)), sgrDim)}
	}
	head := " ── "
	return []segment{
		seg(head, sgrDim),
		seg(title, sgrBold),
		seg(" "+strings.Repeat("─", max(0, w-utf8.RuneCountInString(head)-utf8.RuneCountInString(title))), sgrDim),
	}
}

func (m *model) table(now time.Time, visible int) [][]segment {
	nameWidth := nameMinWidth
	for _, f := range m.snap.Folders {
		nameWidth = max(nameWidth, utf8.RuneCountInString(f.Name))
	}
	nameWidth = min(nameWidth, nameMaxWidth)

	rows := [][]segment{{
		seg(indent+pad("FOLDER", nameWidth)+"  "+pad("STATE", stateWidth+markWidth)+padLeft("FILES", filesWidth)+
			padLeft("SIZE", sizeWidth)+"  "+pad("LAST SYNC", lastWidth)+" NEXT", sgrDim),
	}}
	visible = max(1, visible)
	offset := max(0, m.selected-visible+1)
	for i, f := range m.snap.Folders {
		if i < offset || i >= offset+visible {
			continue
		}
		marker, name := seg(indent), seg(pad(f.Name, nameWidth)+"  ")
		if i == m.selected {
			marker = seg(" ▸ ", fgCyan, sgrBold)
			name.sgr = []int{fgCyan, sgrBold}
		}
		glyph, fg := m.stateGlyph(f.State)
		conflicts := ""
		if n := len(f.Conflicts); n > 0 {
			conflicts = "!" + strconv.Itoa(n)
		}
		rows = append(rows, []segment{
			marker,
			name,
			seg(pad(glyph+" "+f.State.String(), stateWidth), fg),
			seg(pad(conflicts, markWidth), fgRed, sgrBold),
			seg(padLeft(count(f.Files), filesWidth)),
			seg(padLeft(sizeOrDash(f.Size), sizeWidth) + "  "),
			seg(pad(lastSync(now, f.LastSync), lastWidth)+" ", sgrDim),
			seg(next(now, f), sgrDim),
		})
	}
	return rows
}

func (m *model) stateGlyph(s status.State) (glyph string, fg int) {
	switch s {
	case status.Starting:
		return "○", fgBlue
	case status.Idle:
		return "●", fgGreen
	case status.Syncing:
		return spinner[m.frame%len(spinner)], fgCyan
	case status.Failed:
		return "●", fgRed
	case status.NeedsResync, status.NeedsAuth:
		return "●", fgYellow
	case status.Stopped:
		return "○", fgGray
	}
	return "?", fgGray
}

func (m *model) current() (status.Folder, bool) {
	if m.snap == nil || m.selected >= len(m.snap.Folders) {
		return status.Folder{}, false
	}
	return m.snap.Folders[m.selected], true
}

func (m *model) detail(now time.Time, f status.Folder) [][]segment {
	lines := [][]segment{m.rule(f.Name)}
	row := func(label string, value ...segment) {
		lines = append(lines, append([]segment{seg(indent+pad(label, labelWidth), sgrDim)}, value...))
	}

	if p := f.Progress; f.State == status.Syncing && p != nil && (p.Bytes > 0 || len(p.Transferring) > 0) {
		row("syncing", m.progress(*p)...)
	}
	row("path", seg(f.Local))
	row("remote", seg(f.Remote))

	if c := f.LastChange; c == nil {
		row("changed", seg("nothing yet", sgrDim))
	} else {
		value := []segment{
			seg(lastSync(now, c.At) + "   "),
			seg("↑ ", fgCyan), seg(transfer(c.UploadedFiles, c.UploadedBytes) + "   "),
			seg("↓ ", fgCyan), seg(transfer(c.DownloadedFiles, c.DownloadedBytes) + "   "),
		}
		if c.Deleted > 0 {
			value = append(value, seg("del "+strconv.Itoa(c.Deleted)+"   "))
		}
		row("changed", append(value, seg("in "+seconds(c.Seconds), sgrDim))...)
	}

	if f.LocalTotal > 0 {
		row("disk", seg(humanBytes(f.LocalFree)+" free of "+humanBytes(f.LocalTotal)))
	}
	switch {
	case f.RemoteTotal > 0:
		row("quota", seg(humanBytes(f.RemoteUsed)+" used of "+humanBytes(f.RemoteTotal)))
	case f.RemoteUsed > 0:
		row("quota", seg(humanBytes(f.RemoteUsed)+" used, no limit"))
	}
	if len(f.Conflicts) > 0 {
		row("conflicts", seg(strings.Join(f.Conflicts, ", "), fgRed))
	}
	if f.Message != "" {
		row("error", seg(strings.Join(strings.Fields(f.Message), " "), fgRed))
	}
	return lines
}

func (m *model) progress(p status.Progress) []segment {
	var out []segment
	amount := humanBytes(p.Bytes)
	if p.TotalBytes > 0 {
		done := min(p.Bytes, p.TotalBytes)
		filled := int(done * barWidth / p.TotalBytes)
		out = append(out,
			seg(strings.Repeat("█", filled), fgCyan),
			seg(strings.Repeat("░", barWidth-filled), sgrDim),
			seg(" "+padLeft(strconv.Itoa(int(done*100/p.TotalBytes))+"%", 4)+"   "),
		)
		amount += " / " + humanBytes(p.TotalBytes)
	}
	out = append(out, seg(amount+"   "+humanBytes(int64(p.Speed))+"/s   "))
	if len(p.Transferring) > 0 {
		out = append(out, seg(strings.Join(p.Transferring, ", "), sgrDim))
	}
	return out
}

func (m *model) footer() []segment {
	left := []segment{
		seg(" ↑↓", sgrBold), seg(" select   ", sgrDim),
		seg("s", sgrBold), seg(" sync   ", sgrDim),
		seg("a", sgrBold), seg(" sync all   ", sgrDim),
		seg("q", sgrBold), seg(" quit", sgrDim),
	}
	var right []segment
	if m.notice != "" {
		fg := fgGreen
		if m.noticeErr {
			fg = fgRed
		}
		right = []segment{seg(truncate(m.notice, m.contentWidth()-width(left)-2), fg)}
	}
	return spread(m.contentWidth(), left, right)
}

func (m *model) line(segs []segment) string {
	var b strings.Builder
	room := m.width
	for _, s := range segs {
		if room <= 0 {
			break
		}
		text := truncate(s.text, room)
		room -= utf8.RuneCountInString(text)
		codes := make([]string, 0, len(s.sgr))
		for _, c := range s.sgr {
			if m.color || c < 30 {
				codes = append(codes, strconv.Itoa(c))
			}
		}
		if len(codes) == 0 {
			b.WriteString(text)
			continue
		}
		b.WriteString("\x1b[" + strings.Join(codes, ";") + "m" + text + "\x1b[0m")
	}
	return b.String()
}

func spread(total int, left, right []segment) []segment {
	if len(right) == 0 {
		return left
	}
	gap := max(1, total-width(left)-width(right))
	out := append(append([]segment{}, left...), seg(strings.Repeat(" ", gap)))
	return append(out, right...)
}

func width(segs []segment) int {
	n := 0
	for _, s := range segs {
		n += utf8.RuneCountInString(s.text)
	}
	return n
}

func pad(s string, w int) string {
	s = truncate(s, w)
	return s + strings.Repeat(" ", max(0, w-utf8.RuneCountInString(s)))
}

func padLeft(s string, w int) string {
	s = truncate(s, w)
	return strings.Repeat(" ", max(0, w-utf8.RuneCountInString(s))) + s
}

func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= w {
		return s
	}
	r := []rune(s)
	return string(r[:w-1]) + "…"
}

func ago(now, t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := max(0, now.Sub(t))
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d/time.Second)) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	default:
		return strconv.Itoa(int(d/(24*time.Hour))) + "d"
	}
}

func lastSync(now, t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return ago(now, t) + " ago"
}

func next(now time.Time, f status.Folder) string {
	switch {
	case f.State == status.Syncing:
		return "now"
	case f.State == status.Stopped:
		return ""
	case !f.PendingSince.IsZero():
		return "pending " + ago(now, f.PendingSince)
	case !f.RetryAt.IsZero():
		return "retry in " + ago(f.RetryAt, now)
	case !f.FullSyncAt.IsZero():
		return "full in " + ago(f.FullSyncAt, now)
	default:
		return ""
	}
}

func stoppedAll(s *status.Snapshot) bool {
	for _, f := range s.Folders {
		if f.State != status.Stopped {
			return false
		}
	}
	return len(s.Folders) > 0
}

func transfer(files int, bytes int64) string {
	if files == 0 {
		return "none"
	}
	unit := " files "
	if files == 1 {
		unit = " file "
	}
	return strconv.Itoa(files) + unit + humanBytes(bytes)
}

func count(n int) string {
	if n == 0 {
		return "-"
	}
	return strconv.Itoa(n)
}

func sizeOrDash(n int64) string {
	if n == 0 {
		return "-"
	}
	return humanBytes(n)
}

func humanBytes(n int64) string {
	if n < 1000 {
		return strconv.FormatInt(n, 10) + " B"
	}
	units := []string{"kB", "MB", "GB", "TB", "PB"}
	v := float64(n) / 1000
	i := 0
	for v >= 1000 && i < len(units)-1 {
		v /= 1000
		i++
	}
	if v < 100 {
		return strconv.FormatFloat(v, 'f', 1, 64) + " " + units[i]
	}
	return strconv.FormatFloat(v, 'f', 0, 64) + " " + units[i]
}

func seconds(s float64) string {
	if s < 60 {
		return strconv.FormatFloat(s, 'f', 1, 64) + "s"
	}
	return time.Duration(s * float64(time.Second)).Round(time.Second).String()
}
