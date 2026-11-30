package engine

import (
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/accounting"
	"github.com/rclone/rclone/fs/rc"
)

const progressInterval = time.Second

// Progress is a snapshot of a running sync.
type Progress struct {
	Bytes      int64
	TotalBytes int64
	// Speed is the average transfer rate in bytes per second.
	Speed float64
	// Transferring are the paths of the files in transfer now.
	Transferring []string
}

func progressOf(stats *accounting.StatsInfo) Progress {
	out, err := stats.RemoteStats(false)
	if err != nil {
		fs.Errorf(nil, "mrdrive: read transfer stats: %v", err)
		return Progress{}
	}
	var p Progress
	p.Bytes = int64Param(out, "bytes")
	p.TotalBytes = int64Param(out, "totalBytes")
	if speed, err := out.GetFloat64("speed"); err == nil {
		p.Speed = speed
	}
	if transfers, ok := out["transferring"].([]rc.Params); ok {
		for _, t := range transfers {
			if name, ok := t["name"].(string); ok {
				p.Transferring = append(p.Transferring, name)
			}
		}
	}
	return p
}

func int64Param(p rc.Params, key string) int64 {
	v, err := p.GetInt64(key)
	if err != nil {
		return 0
	}
	return v
}

func reportProgress(stats *accounting.StatsInfo, report func(Progress), stop <-chan struct{}) {
	ticker := time.NewTicker(progressInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			report(progressOf(stats))
		}
	}
}
