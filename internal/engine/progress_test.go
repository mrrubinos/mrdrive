package engine

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/rclone/rclone/fs/accounting"
)

func TestProgressOf(t *testing.T) {
	ctx := t.Context()
	const group = "mrdrive-test-progress"
	stats := accounting.NewStatsGroup(ctx, group)
	t.Cleanup(func() { deleteStats(ctx, group) })

	tr := stats.NewTransferRemoteSize("dir/big.bin", 1000, nil, nil)
	acc := tr.Account(ctx, io.NopCloser(strings.NewReader(strings.Repeat("x", 1000))))
	if _, err := io.CopyN(io.Discard, acc, 400); err != nil {
		t.Fatal(err)
	}

	p := progressOf(stats)
	if p.Bytes != 400 || p.TotalBytes < 1000 || !slices.Equal(p.Transferring, []string{"dir/big.bin"}) {
		t.Errorf("progress = %+v, want 400 of at least 1000 bytes in dir/big.bin", p)
	}

	if err := acc.Close(); err != nil {
		t.Fatal(err)
	}
	tr.Done(ctx, nil)
	if p := progressOf(stats); len(p.Transferring) != 0 {
		t.Errorf("transferring after Done = %q, want none", p.Transferring)
	}
}
