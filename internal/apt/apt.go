// Package apt lists manually installed dpkg packages as removal candidates,
// along with their files, reverse dependencies and protection status.
package apt

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/cjbarker/app-cleaner/internal/model"
)

// Available reports whether dpkg is present on this system.
func Available() bool {
	_, err := exec.LookPath("dpkg-query")
	return err == nil
}

// metaRoots matches distro metapackages whose hard dependencies make up the
// base system or desktop; everything they pull in is protected.
var metaRoots = regexp.MustCompile(`^(ubuntu|kubuntu|xubuntu|lubuntu|ubuntu-mate|ubuntu-budgie|ubuntu-unity|edubuntu|ubuntucinnamon)-(desktop|desktop-minimal|minimal|standard|server|server-minimal)$`)

var protectedNames = []struct {
	re     *regexp.Regexp
	reason string
}{
	{regexp.MustCompile(`^linux-`), "kernel"},
	{regexp.MustCompile(`firmware|microcode`), "firmware"},
	{regexp.MustCompile(`^(grub|shim|efibootmgr|initramfs-tools)`), "boot"},
	{regexp.MustCompile(`^(apt|apt-.*|dpkg|debconf|snapd|flatpak|ubuntu-.*|update-manager.*|unattended-upgrades)$`), "package management / distro"},
	{regexp.MustCompile(`^(systemd.*|dbus.*|udev|sudo|polkitd|cryptsetup.*|lvm2|mdadm)$`), "core system"},
	{regexp.MustCompile(`^(network-manager.*|netplan.*|wpasupplicant|openssh-server)$`), "networking / remote access"},
	{regexp.MustCompile(`^(gdm3|gnome-shell|xorg|xserver-.*|pipewire.*|wireplumber|pulseaudio|nvidia-driver-.*)$`), "desktop session"},
}

// Load returns every manually installed package, with apt-level
// protections and reverse dependencies already filled in.
func Load() ([]*model.Package, error) {
	out, err := exec.Command("dpkg-query", "-W", "-f="+dpkgFormat).Output()
	if err != nil {
		return nil, fmt.Errorf("dpkg-query: %w", err)
	}
	all, err := parseDpkgQuery(bytes.NewReader(out))
	if err != nil {
		return nil, err
	}
	manualOut, err := exec.Command("apt-mark", "showmanual").Output()
	if err != nil {
		return nil, fmt.Errorf("apt-mark showmanual: %w", err)
	}
	manual := map[string]bool{}
	for _, l := range strings.Fields(string(manualOut)) {
		manual[l] = true
	}

	g := newGraph(all)
	hard, soft := g.reverseDeps()
	var roots []string
	for name := range g.pkgs {
		if metaRoots.MatchString(name) {
			roots = append(roots, name)
		}
	}
	base := g.closure(roots)

	manualNames := map[string]bool{}
	for i := range all {
		if d := &all[i]; d.Status == "installed" && (manual[d.Key] || manual[d.Name]) {
			manualNames[d.Name] = true
		}
	}

	var pkgs []*model.Package
	for i := range all {
		d := &all[i]
		if d.Status != "installed" || !manualNames[d.Name] {
			continue
		}
		p := &model.Package{
			Source:        model.APT,
			Name:          d.Key,
			Version:       d.Version,
			RequiredBy:    hard[d.Name],
			RecommendedBy: soft[d.Name],
			Protected:     protection(d, base),
		}
		var c classified
		if err := readFileList(d, c.add); err != nil {
			return nil, err
		}
		if p.Protected == "" && len(c.execs) == 0 && len(c.files) < metaFiles {
			// A metapackage is in use while the tools it pulls in are.
			for _, group := range append(append([][]string{}, d.PreDepends...), d.Depends...) {
				for dep := range g.satisfiers(group) {
					for _, variant := range g.pkgs[dep] {
						var depFiles classified
						if err := readFileList(variant, depFiles.add); err != nil {
							return nil, err
						}
						c.execs = append(c.execs, depFiles.execs...)
					}
				}
			}
		}
		if p.Protected == "" {
			// A package is in use if anything removing it would take away
			// is, which matters most for metapackages with no files.
			p.AutoDeps = g.exclusiveDeps(d.Name, manualNames)
			for _, dep := range p.AutoDeps {
				for _, variant := range g.pkgs[dep] {
					if err := readFileList(variant, c.add); err != nil {
						return nil, err
					}
				}
			}
		}
		p.Executables, p.Files, p.Units, p.DesktopIDs = c.execs, c.files, c.units, c.desktop
		pkgs = append(pkgs, p)
	}
	return pkgs, nil
}

func protection(d *dpkgPkg, base map[string]string) string {
	switch {
	case d.Essential:
		return "essential package"
	case d.Priority == "required" || d.Priority == "important":
		return "priority " + d.Priority
	}
	for _, pn := range protectedNames {
		if pn.re.MatchString(d.Name) {
			return pn.reason
		}
	}
	if root, ok := base[d.Name]; ok {
		if root == d.Name {
			return "distro metapackage"
		}
		return "dependency of " + root
	}
	return ""
}

func readFileList(d *dpkgPkg, fn func(string)) error {
	path := "/var/lib/dpkg/info/" + d.Key + ".list"
	if _, err := os.Stat(path); err != nil {
		// Multi-Arch: same packages list their files as name:arch.list.
		matches, _ := filepath.Glob("/var/lib/dpkg/info/" + d.Name + ":*.list")
		if len(matches) == 0 {
			return nil
		}
		path = matches[0]
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fn(sc.Text())
	}
	return sc.Err()
}

// maxFiles caps the fallback file list so huge packages stay cheap to stat.
const maxFiles = 1000

// metaFiles is the file count below which a package without executables is
// treated as a metapackage.
const metaFiles = 5

var (
	execDirs  = []string{"/usr/bin/", "/usr/sbin/", "/bin/", "/sbin/", "/usr/games/", "/usr/libexec/"}
	unitDirs  = []string{"/usr/lib/systemd/system/", "/lib/systemd/system/"}
	skipDirs  = []string{"/usr/share/doc/", "/usr/share/man/", "/usr/share/locale/", "/usr/share/info/", "/usr/share/lintian/", "/usr/share/bug/", "/etc/"}
	unitTypes = []string{".service", ".socket", ".timer", ".path"}
)

type classified struct {
	execs, files, units, desktop []string
}

func (c *classified) add(path string) {
	if hasAnyPrefix(path, execDirs) {
		c.execs = append(c.execs, path)
		return
	}
	for _, dir := range unitDirs {
		rest, ok := strings.CutPrefix(path, dir)
		if ok && !strings.Contains(rest, "/") && !strings.Contains(rest, "@.") && hasAnySuffix(rest, unitTypes) {
			c.units = append(c.units, rest)
			return
		}
	}
	if id, ok := strings.CutPrefix(path, "/usr/share/applications/"); ok && strings.HasSuffix(id, ".desktop") {
		c.desktop = append(c.desktop, strings.TrimSuffix(id, ".desktop"))
		return
	}
	if len(c.files) < maxFiles && !hasAnyPrefix(path, skipDirs) && strings.Count(path, "/") > 2 {
		c.files = append(c.files, path)
	}
}

// SimulateRemoval returns every package apt would remove, including
// auto-installed dependencies freed up, if the given packages were removed.
func SimulateRemoval(names []string) ([]string, error) {
	args := append([]string{"-s", "--auto-remove", "remove"}, names...)
	out, err := exec.Command("apt-get", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("apt-get -s remove: %w", err)
	}
	return parseSimulation(bytes.NewReader(out)), nil
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func hasAnySuffix(s string, suffixes []string) bool {
	for _, p := range suffixes {
		if strings.HasSuffix(s, p) {
			return true
		}
	}
	return false
}
