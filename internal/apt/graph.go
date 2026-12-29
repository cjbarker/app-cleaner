package apt

import "sort"

// graph is the dependency graph of installed dpkg packages, keyed by
// package name (architectures of the same package are merged).
type graph struct {
	pkgs      map[string][]*dpkgPkg
	providers map[string]map[string]bool // real or virtual name -> installed package names
}

func newGraph(all []dpkgPkg) *graph {
	g := &graph{pkgs: map[string][]*dpkgPkg{}, providers: map[string]map[string]bool{}}
	for i := range all {
		p := &all[i]
		if p.Status != "installed" {
			continue
		}
		g.pkgs[p.Name] = append(g.pkgs[p.Name], p)
		g.provide(p.Name, p.Name)
		for _, v := range p.Provides {
			g.provide(v, p.Name)
		}
	}
	return g
}

func (g *graph) provide(what, by string) {
	if g.providers[what] == nil {
		g.providers[what] = map[string]bool{}
	}
	g.providers[what][by] = true
}

// satisfiers returns the installed packages that satisfy any alternative of
// a dependency group.
func (g *graph) satisfiers(group []string) map[string]bool {
	out := map[string]bool{}
	for _, alt := range group {
		for name := range g.providers[alt] {
			out[name] = true
		}
	}
	return out
}

// reverseDeps returns, for each installed package, which other installed
// packages hard-depend on it (no other installed package could satisfy the
// dependency) and which only recommend it.
func (g *graph) reverseDeps() (hard, soft map[string][]string) {
	hardSet := map[string]map[string]bool{}
	softSet := map[string]map[string]bool{}
	add := func(m map[string]map[string]bool, target, by string) {
		if target == by {
			return
		}
		if m[target] == nil {
			m[target] = map[string]bool{}
		}
		m[target][by] = true
	}
	for name, variants := range g.pkgs {
		for _, p := range variants {
			for _, group := range append(append([][]string{}, p.PreDepends...), p.Depends...) {
				sat := g.satisfiers(group)
				if sat[name] {
					continue // self-satisfied, e.g. via its own Provides
				}
				if len(sat) == 1 {
					for only := range sat {
						add(hardSet, only, name)
					}
				}
			}
			for _, group := range p.Recommends {
				for s := range g.satisfiers(group) {
					add(softSet, s, name)
				}
			}
		}
	}
	return flatten(hardSet), flatten(softSet)
}

// closure walks hard dependencies from each root and returns every package
// reached, mapped to the root that pulled it in. Alternatives are followed
// conservatively: every installed satisfier is included.
func (g *graph) closure(roots []string) map[string]string {
	seen := map[string]string{}
	for _, root := range roots {
		if _, ok := g.pkgs[root]; !ok {
			continue
		}
		queue := []string{root}
		for len(queue) > 0 {
			name := queue[0]
			queue = queue[1:]
			if _, ok := seen[name]; ok {
				continue
			}
			seen[name] = root
			for _, p := range g.pkgs[name] {
				for _, group := range append(append([][]string{}, p.PreDepends...), p.Depends...) {
					for s := range g.satisfiers(group) {
						queue = append(queue, s)
					}
				}
			}
		}
	}
	return seen
}

// exclusiveDeps returns the auto-installed packages that only target keeps
// installed: reachable from it, but not from any other manual package. These
// are what `apt autoremove` would take away after removing target. Like apt,
// Recommends are followed.
func (g *graph) exclusiveDeps(target string, manual map[string]bool) []string {
	kept := map[string]bool{}
	var roots []string
	for name := range manual {
		if name != target {
			roots = append(roots, name)
		}
	}
	g.walk(roots, kept)
	reach := map[string]bool{}
	g.walk([]string{target}, reach)
	var out []string
	for name := range reach {
		if name != target && !kept[name] && !manual[name] {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// walk marks every package reachable from roots via Pre-Depends, Depends
// and Recommends.
func (g *graph) walk(roots []string, seen map[string]bool) {
	queue := append([]string{}, roots...)
	for len(queue) > 0 {
		name := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if seen[name] {
			continue
		}
		if _, ok := g.pkgs[name]; !ok {
			continue
		}
		seen[name] = true
		for _, p := range g.pkgs[name] {
			for _, groups := range [][][]string{p.PreDepends, p.Depends, p.Recommends} {
				for _, group := range groups {
					for s := range g.satisfiers(group) {
						if !seen[s] {
							queue = append(queue, s)
						}
					}
				}
			}
		}
	}
}

func flatten(m map[string]map[string]bool) map[string][]string {
	out := make(map[string][]string, len(m))
	for k, set := range m {
		for v := range set {
			out[k] = append(out[k], v)
		}
		sort.Strings(out[k])
	}
	return out
}
