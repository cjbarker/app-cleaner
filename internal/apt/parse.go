package apt

import (
	"bufio"
	"io"
	"strings"
)

// dpkgFormat is the dpkg-query format string; fields are tab separated in
// the order parseDpkgQuery expects.
const dpkgFormat = "${binary:Package}\t${Package}\t${db:Status-Status}\t${Essential}\t${Priority}\t${Version}\t${Pre-Depends}\t${Depends}\t${Recommends}\t${Provides}\n"

type dpkgPkg struct {
	Key        string // binary:Package, e.g. "libfoo1:i386"; used for file lists and removal
	Name       string // Package, used for dependency resolution
	Status     string
	Essential  bool
	Priority   string
	Version    string
	PreDepends [][]string
	Depends    [][]string
	Recommends [][]string
	Provides   []string
}

func parseDpkgQuery(r io.Reader) ([]dpkgPkg, error) {
	var out []dpkgPkg
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		if len(f) != 10 {
			continue
		}
		p := dpkgPkg{
			Key:        f[0],
			Name:       f[1],
			Status:     f[2],
			Essential:  f[3] == "yes",
			Priority:   f[4],
			Version:    f[5],
			PreDepends: parseRelations(f[6]),
			Depends:    parseRelations(f[7]),
			Recommends: parseRelations(f[8]),
		}
		for _, g := range parseRelations(f[9]) {
			p.Provides = append(p.Provides, g...)
		}
		out = append(out, p)
	}
	return out, sc.Err()
}

// parseRelations parses a Debian relationship field such as
// "libc6 (>= 2.34), default-dbus | dbus:any" into groups of alternatives,
// dropping version constraints and architecture qualifiers.
func parseRelations(s string) [][]string {
	var groups [][]string
	for _, clause := range strings.Split(s, ",") {
		var alts []string
		for _, alt := range strings.Split(clause, "|") {
			name := relationName(alt)
			if name != "" {
				alts = append(alts, name)
			}
		}
		if len(alts) > 0 {
			groups = append(groups, alts)
		}
	}
	return groups
}

func relationName(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, " (["); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, ':'); i >= 0 {
		s = s[:i]
	}
	return s
}

// parseSimulation extracts package names from "Remv" lines of
// `apt-get -s remove` output.
func parseSimulation(r io.Reader) []string {
	var names []string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 && f[0] == "Remv" {
			names = append(names, f[1])
		}
	}
	return names
}
