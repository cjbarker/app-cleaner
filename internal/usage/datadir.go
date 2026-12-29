package usage

import (
	"io/fs"
	"path/filepath"
	"time"

	"github.com/cjbarker/app-cleaner/internal/model"
)

// maxWalk bounds how many entries are visited per data directory.
const maxWalk = 200_000

// AddDataDirs records the newest file modification under each package's
// per-user data directories; apps write config, state or cache when run.
// Directories and symlinks are ignored because snapd touches them on refresh.
func AddDataDirs(pkgs []*model.Package) {
	for _, p := range pkgs {
		var newest time.Time
		var newestPath string
		for _, dir := range p.DataDirs {
			visited := 0
			filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if visited++; visited > maxWalk {
					return filepath.SkipAll
				}
				if !d.Type().IsRegular() {
					return nil
				}
				fi, err := d.Info()
				if err == nil && fi.ModTime().After(newest) {
					newest, newestPath = fi.ModTime(), path
				}
				return nil
			})
		}
		if !newest.IsZero() {
			p.AddSignal(model.Signal{
				Kind: "data-dir", Time: newest, IsUse: true,
				Detail: "wrote " + newestPath, Confidence: model.Medium,
			})
		}
	}
}
