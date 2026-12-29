// Package snap lists installed snaps as removal candidates.
package snap

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/cjbarker/app-cleaner/internal/model"
)

func Available() bool {
	_, err := exec.LookPath("snap")
	return err == nil
}

// protectedSnaps are part of the desktop's snap integration.
var protectedSnaps = map[string]string{
	"snapd":                     "snap infrastructure",
	"snapd-desktop-integration": "snap infrastructure",
	"firmware-updater":          "firmware",
}

type meta struct {
	Type      string
	Base      string
	Apps      []string
	Daemons   []string // system-scope daemon apps
	Providers []string // default-provider snaps of content plugs
	Content   bool     // declares a content slot, i.e. is a shared runtime
}

// Load returns installed snaps. homes are the home directories whose
// ~/snap/<name> data directories count as usage evidence.
func Load(homes []string) ([]*model.Package, error) {
	out, err := exec.Command("snap", "list").Output()
	if err != nil {
		return nil, fmt.Errorf("snap list: %w", err)
	}
	type entry struct {
		name, version string
		meta          meta
	}
	var entries []entry
	for i, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if i == 0 || len(f) < 2 {
			continue // header or blank
		}
		e := entry{name: f[0], version: f[1]}
		if m, err := readMeta(e.name); err == nil {
			e.meta = m
		}
		entries = append(entries, e)
	}

	users := map[string][]string{}
	for _, e := range entries {
		if e.meta.Base != "" {
			users[e.meta.Base] = append(users[e.meta.Base], e.name)
		}
		for _, p := range e.meta.Providers {
			users[p] = append(users[p], e.name)
		}
	}

	var pkgs []*model.Package
	for _, e := range entries {
		p := &model.Package{
			Source:      model.Snap,
			Name:        e.name,
			Version:     e.version,
			RequiredBy:  dedupe(users[e.name]),
			InstalledAt: installedAt(e.name),
		}
		switch e.meta.Type {
		case "snapd", "os", "kernel", "gadget":
			p.Protected = "snap type " + e.meta.Type
		case "base":
			p.Runtime = true
		}
		if e.meta.Content {
			p.Runtime = true
		}
		if r, ok := protectedSnaps[e.name]; ok {
			p.Protected = r
		}
		for _, app := range e.meta.Apps {
			cmd := e.name + "." + app
			if app == e.name {
				cmd = e.name
			}
			p.Commands = append(p.Commands, cmd)
			p.DesktopIDs = append(p.DesktopIDs, e.name+"_"+app)
		}
		for _, d := range e.meta.Daemons {
			p.Units = append(p.Units, "snap."+e.name+"."+d+".service")
		}
		for _, h := range homes {
			p.DataDirs = append(p.DataDirs, filepath.Join(h, "snap", e.name))
		}
		p.DataDirs = append(p.DataDirs, filepath.Join("/var/snap", e.name))
		pkgs = append(pkgs, p)
	}
	return pkgs, nil
}

func readMeta(name string) (meta, error) {
	f, err := os.Open(filepath.Join("/snap", name, "current/meta/snap.yaml"))
	if err != nil {
		return meta{}, err
	}
	defer f.Close()
	return parseMeta(f)
}

// parseMeta reads the few snap.yaml keys needed, relying on the fixed
// two-space indentation snapcraft emits rather than a full YAML parser.
func parseMeta(r io.Reader) (meta, error) {
	var m meta
	var section, app string
	var isDaemon, userScope bool
	flush := func() {
		if section == "apps" && app != "" && isDaemon && !userScope {
			m.Daemons = append(m.Daemons, app)
		}
		isDaemon, userScope = false, false
	}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		key, val, _ := strings.Cut(trimmed, ":")
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		switch {
		case indent == 0:
			flush()
			section, app = key, ""
			switch key {
			case "type":
				m.Type = val
			case "base":
				m.Base = val
			}
		case indent == 2 && section == "apps":
			flush()
			app = key
			m.Apps = append(m.Apps, key)
		case indent >= 4 && section == "apps" && key == "daemon":
			isDaemon = true
		case indent >= 4 && section == "apps" && key == "daemon-scope":
			userScope = val == "user"
		case section == "plugs" && key == "default-provider":
			provider, _, _ := strings.Cut(val, ":")
			m.Providers = append(m.Providers, provider)
		case section == "slots" && key == "interface" && val == "content":
			m.Content = true
		}
	}
	flush()
	m.Providers = dedupe(m.Providers)
	return m, sc.Err()
}

// installedAt approximates install time with the oldest revision still on
// disk; refreshes make this later than the real install, never earlier.
func installedAt(name string) time.Time {
	files, _ := filepath.Glob("/var/lib/snapd/snaps/" + name + "_*.snap")
	var oldest time.Time
	for _, f := range files {
		fi, err := os.Stat(f)
		if err == nil && (oldest.IsZero() || fi.ModTime().Before(oldest)) {
			oldest = fi.ModTime()
		}
	}
	return oldest
}

func dedupe(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	sort.Strings(s)
	out := s[:1]
	for _, v := range s[1:] {
		if v != out[len(out)-1] {
			out = append(out, v)
		}
	}
	return out
}
