// Package flatpak lists installed flatpak applications as removal candidates.
// Runtimes are left to `flatpak uninstall --unused`.
package flatpak

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/cjbarker/app-cleaner/internal/model"
)

func Available() bool {
	_, err := exec.LookPath("flatpak")
	return err == nil
}

// Load returns installed flatpak apps. homes are scanned for ~/.var/app
// data directories and per-user installations.
func Load(homes []string) ([]*model.Package, error) {
	out, err := exec.Command("flatpak", "list", "--app", "--columns=application,installation,version").Output()
	if err != nil {
		return nil, fmt.Errorf("flatpak list: %w", err)
	}
	var pkgs []*model.Package
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 2 || f[0] == "" {
			continue
		}
		id, scope := f[0], f[1]
		p := &model.Package{
			Source:     model.Flatpak,
			Name:       id,
			Scope:      scope,
			Commands:   []string{id},
			DesktopIDs: []string{id},
		}
		if len(f) > 2 {
			p.Version = f[2]
		}
		dirs := []string{"/var/lib/flatpak/app/" + id}
		for _, h := range homes {
			p.DataDirs = append(p.DataDirs, filepath.Join(h, ".var/app", id))
			dirs = append(dirs, filepath.Join(h, ".local/share/flatpak/app", id))
		}
		p.InstalledAt = installedAt(dirs)
		pkgs = append(pkgs, p)
	}
	return pkgs, nil
}

// installedAt uses the change time of the app's top-level directory, which
// is created on install and left alone by updates (they add deploy dirs
// further down).
func installedAt(dirs []string) time.Time {
	for _, d := range dirs {
		fi, err := os.Stat(d)
		if err != nil {
			continue
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			return time.Unix(st.Ctim.Unix())
		}
		return fi.ModTime()
	}
	return time.Time{}
}
