package usage

import (
	"os"
	"syscall"
	"time"

	"github.com/cjbarker/app-cleaner/internal/model"
	"github.com/cjbarker/app-cleaner/internal/sysinfo"
)

// writeSlack absorbs the gap between dpkg setting a file's atime and the
// inode change that follows, so a never-read file isn't counted as read.
const writeSlack = 2 * time.Second

// FileStats summarizes access-time evidence across all scanned executables,
// so the caller can warn when something reads every file on the system.
type FileStats struct {
	Executables    int
	RecentlyRead   int // executables read in the last 48 hours
	UntrackedFiles int // files on mounts that don't record access times
}

// fileEvent is the last moment a file is known to be unused after: its
// access time if it was read since being written, otherwise its change time.
type fileEvent struct {
	path  string
	ino   uint64
	time  time.Time
	isUse bool
}

func statEvent(path string, mounts *sysinfo.Mounts) (fileEvent, bool, bool) {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return fileEvent{}, false, true
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fileEvent{}, false, true
	}
	if !mounts.TracksAtime(path) {
		return fileEvent{}, false, false
	}
	atime := time.Unix(st.Atim.Unix())
	ctime := time.Unix(st.Ctim.Unix())
	if atime.After(ctime.Add(writeSlack)) {
		return fileEvent{path: path, ino: st.Ino, time: atime, isUse: true}, true, true
	}
	return fileEvent{path: path, ino: st.Ino, time: ctime}, true, true
}

// AddFileSignals attaches one access-time signal per apt package, from the
// most recently read (or written) of its executables and other files.
// Evidence from executables is high confidence; from other files medium for
// a read and low for a never-read bound.
func AddFileSignals(pkgs []*model.Package, mounts *sysinfo.Mounts, now time.Time) FileStats {
	var stats FileStats
	for _, p := range pkgs {
		if p.Source != model.APT {
			continue // snap and flatpak files live on read-only images
		}
		seen := map[uint64]bool{}
		var best fileEvent
		bestIsExec, found := false, false
		consider := func(paths []string, isExec bool) {
			for _, path := range paths {
				ev, ok, tracked := statEvent(path, mounts)
				if !tracked {
					stats.UntrackedFiles++
				}
				if !ok || seen[ev.ino] {
					continue
				}
				seen[ev.ino] = true
				if isExec {
					stats.Executables++
					if ev.isUse && now.Sub(ev.time) < 48*time.Hour {
						stats.RecentlyRead++
					}
				}
				if !found || ev.time.After(best.time) {
					best, bestIsExec, found = ev, isExec, true
				}
			}
		}
		consider(p.Executables, true)
		consider(p.Files, false)
		if !found {
			continue
		}
		s := model.Signal{Kind: "file-atime", Time: best.time, IsUse: best.isUse, Detail: best.path + " read", Confidence: model.Medium}
		if bestIsExec {
			s.Kind, s.Confidence = "exec-atime", model.High
		}
		if !best.isUse {
			s.Detail = best.path + " not read since installed/upgraded"
			if !bestIsExec {
				s.Confidence = model.Low
			}
		}
		p.AddSignal(s)
	}
	return stats
}
