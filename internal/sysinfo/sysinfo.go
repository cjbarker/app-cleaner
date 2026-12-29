// Package sysinfo answers questions about the environment the scan runs in:
// whose home directories are visible, whether the journal is readable and
// which mounts record access times.
package sysinfo

import (
	"bufio"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strings"
)

func IsRoot() bool { return os.Geteuid() == 0 }

// Homes returns the home directories to scan for per-user evidence: every
// user's when running as root, otherwise only the caller's.
func Homes() []string {
	if !IsRoot() {
		if h, err := os.UserHomeDir(); err == nil {
			return []string{h}
		}
		return nil
	}
	homes, _ := filepath.Glob("/home/*")
	if _, err := os.Stat("/root"); err == nil {
		homes = append(homes, "/root")
	}
	var dirs []string
	for _, h := range homes {
		if fi, err := os.Stat(h); err == nil && fi.IsDir() {
			dirs = append(dirs, h)
		}
	}
	return dirs
}

// JournalReadable reports whether the system journal is fully readable:
// root, or a member of a group systemd grants journal access to.
func JournalReadable() bool {
	if IsRoot() {
		return true
	}
	u, err := user.Current()
	if err != nil {
		return false
	}
	gids, err := u.GroupIds()
	if err != nil {
		return false
	}
	for _, gid := range gids {
		g, err := user.LookupGroupId(gid)
		if err != nil {
			continue
		}
		switch g.Name {
		case "adm", "systemd-journal", "wheel":
			return true
		}
	}
	return false
}

type mount struct {
	point string
	opts  string
}

// Mounts knows the mount options of every mounted filesystem.
type Mounts struct{ list []mount }

func LoadMounts() *Mounts {
	m := &Mounts{}
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return m
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		// Fields: id parent major:minor root mountpoint options ...
		fields := strings.Fields(sc.Text())
		if len(fields) < 6 {
			continue
		}
		m.list = append(m.list, mount{point: unescape(fields[4]), opts: fields[5]})
	}
	// Longest mount point first so the first prefix match is the right one.
	sort.SliceStable(m.list, func(i, j int) bool { return len(m.list[i].point) > len(m.list[j].point) })
	return m
}

// TracksAtime reports whether reads of path update its access time.
func (m *Mounts) TracksAtime(path string) bool {
	for _, mt := range m.list {
		if mt.point == "/" || path == mt.point || strings.HasPrefix(path, mt.point+"/") {
			for _, o := range strings.Split(mt.opts, ",") {
				if o == "noatime" || o == "ro" {
					return false
				}
			}
			return true
		}
	}
	return true
}

// unescape decodes the octal escapes mountinfo uses for spaces and tabs.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	r := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	return r.Replace(s)
}
