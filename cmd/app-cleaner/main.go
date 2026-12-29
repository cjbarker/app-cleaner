// Command app-cleaner finds installed applications and services that have
// not been used for a given time and that nothing else depends on, and
// recommends removing them. It never removes anything itself.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/cjbarker/app-cleaner/internal/analyze"
	"github.com/cjbarker/app-cleaner/internal/apt"
	"github.com/cjbarker/app-cleaner/internal/duration"
	"github.com/cjbarker/app-cleaner/internal/flatpak"
	"github.com/cjbarker/app-cleaner/internal/model"
	"github.com/cjbarker/app-cleaner/internal/report"
	"github.com/cjbarker/app-cleaner/internal/snap"
	"github.com/cjbarker/app-cleaner/internal/sysinfo"
	"github.com/cjbarker/app-cleaner/internal/usage"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usageText = `Usage: app-cleaner [flags]

Lists manually installed apt packages, snaps and flatpaks that have not been
used for --unused-for and that no other installed software depends on.
Nothing is removed; use --script to generate a removal script to review.

Run with sudo to include every user's usage history.

Flags:
`

func main() {
	unusedFor := flag.String("unused-for", "90d", "minimum continuous time unused, e.g. 90d, 12w, 6m, 1y")
	sources := flag.String("sources", "apt,snap,flatpak", "comma-separated package sources to check")
	all := flag.Bool("all", false, "list every package checked, not only removal candidates")
	verbose := flag.Bool("verbose", false, "show the usage evidence for each package")
	asJSON := flag.Bool("json", false, "print the full report as JSON")
	script := flag.Bool("script", false, "print a shell script that removes the candidates")
	list := flag.Bool("list", false, "print removal candidates as tab-separated lines: source, name, scope, confidence, days unused, reason")
	minConfidence := flag.String("min-confidence", "low", "only recommend removals with at least this confidence: low, medium or high")
	exclude := flag.String("exclude", "", "comma-separated package names or globs never to recommend this run, e.g. 'wine*,lib*'")
	keepFile := flag.String("keep-file", "", "file of package names or globs never to recommend (default ~/.config/app-cleaner/keep)")
	noJournal := flag.Bool("no-journal", false, "skip journal lookups for services (faster)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Usage = func() {
		fmt.Fprint(os.Stderr, usageText)
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println("app-cleaner", version)
		return
	}
	if flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}

	if countTrue(*asJSON, *script, *list) > 1 {
		fatal(fmt.Errorf("choose only one of --json, --script and --list"))
	}
	threshold, err := duration.Parse(*unusedFor)
	if err != nil {
		fatal(err)
	}
	minConf, err := model.ParseConfidence(*minConfidence)
	if err != nil {
		fatal(err)
	}
	if *keepFile == "" {
		*keepFile = filepath.Join(configHome(), "app-cleaner", "keep")
	}
	keepPatterns, err := loadKeep(*keepFile)
	if err != nil {
		fatal(err)
	}
	excludePatterns, err := splitPatterns(*exclude)
	if err != nil {
		fatal(err)
	}
	keep := func(name string) string {
		switch {
		case matchAny(excludePatterns, name):
			return "excluded with --exclude"
		case matchAny(keepPatterns, name):
			return "in keep list"
		}
		return ""
	}

	now := time.Now()
	homes := sysinfo.Homes()
	var warnings []string
	if !sysinfo.IsRoot() {
		warnings = append(warnings, "not running as root: only your home directory was checked, so snap and flatpak verdicts have lower confidence; run with sudo for the full picture")
	}
	journal := !*noJournal && sysinfo.JournalReadable()
	if !*noJournal && !journal {
		warnings = append(warnings, "the system journal isn't readable by you, so service history is limited to the current boot")
	}

	var pkgs []*model.Package
	for _, src := range strings.Split(*sources, ",") {
		var loaded []*model.Package
		var err error
		switch strings.TrimSpace(src) {
		case "apt":
			if !apt.Available() {
				continue
			}
			loaded, err = apt.Load()
		case "snap":
			if !snap.Available() {
				continue
			}
			loaded, err = snap.Load(homes)
		case "flatpak":
			if !flatpak.Available() {
				continue
			}
			loaded, err = flatpak.Load(homes)
		default:
			fatal(fmt.Errorf("unknown source %q (want apt, snap or flatpak)", src))
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("skipped %s: %v", src, err))
			continue
		}
		pkgs = append(pkgs, loaded...)
	}

	// Evidence is only gathered for packages that could be recommended.
	var judged []*model.Package
	for _, p := range pkgs {
		if p.Protected == "" && !p.Runtime {
			judged = append(judged, p)
		}
	}
	ix := usage.NewIndex(judged)
	usage.AddRunning(ix, now)
	usage.AddRecentFiles(ix, homes)
	usage.AddDataDirs(judged)
	usage.AddUnits(judged, journal, now)
	stats := usage.AddFileSignals(judged, sysinfo.LoadMounts(), now)
	if stats.UntrackedFiles > 0 {
		warnings = append(warnings, fmt.Sprintf("%d package files are on noatime or read-only mounts, so their access times couldn't be used", stats.UntrackedFiles))
	}
	if stats.Executables > 200 && stats.RecentlyRead*2 > stats.Executables {
		warnings = append(warnings, fmt.Sprintf("%d of %d executables were read in the last 48 hours; a backup, antivirus or indexer may be reading every file, which makes unused packages look used",
			stats.RecentlyRead, stats.Executables))
	}

	rep := &report.Report{
		GeneratedAt:   now,
		ThresholdDays: int(threshold.Hours() / 24),
		Results: analyze.Analyze(pkgs, analyze.Options{
			Threshold: threshold, Now: now, Keep: keep, AllHomes: sysinfo.IsRoot(),
		}),
	}
	rep.Warnings = warnings
	rep.DropBelow(minConf)
	rep.AlsoAutoremoved = autoremoved(rep.Removals())

	switch {
	case *asJSON:
		if err := rep.JSON(os.Stdout); err != nil {
			fatal(err)
		}
	case *script:
		rep.Script(os.Stdout)
	case *list:
		rep.List(os.Stdout)
	default:
		rep.Text(os.Stdout, *all, *verbose)
	}
}

// autoremoved asks apt which extra packages removing the apt candidates
// would free up.
func autoremoved(removals []model.Result) []string {
	var names []string
	chosen := map[string]bool{}
	for _, r := range removals {
		if r.Package.Source == model.APT {
			names = append(names, r.Package.Name)
			chosen[r.Package.Name] = true
		}
	}
	if len(names) == 0 {
		return nil
	}
	removed, err := apt.SimulateRemoval(names)
	if err != nil {
		return nil
	}
	var extra []string
	for _, n := range removed {
		base, _, _ := strings.Cut(n, ":")
		if !chosen[n] && !chosen[base] {
			extra = append(extra, n)
		}
	}
	return extra
}

// configHome is the invoking user's config directory, even under sudo.
func configHome() string {
	if sudoUser := os.Getenv("SUDO_USER"); sudoUser != "" && sysinfo.IsRoot() {
		if u, err := user.Lookup(sudoUser); err == nil {
			return filepath.Join(u.HomeDir, ".config")
		}
	}
	if dir, err := os.UserConfigDir(); err == nil {
		return dir
	}
	return "."
}

// loadKeep reads one package name or glob per line; # starts a comment.
// A missing file means an empty keep list.
func loadKeep(file string) ([]string, error) {
	f, err := os.Open(file)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var patterns []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		if line = strings.TrimSpace(line); line != "" {
			if _, err := path.Match(line, ""); err != nil {
				return nil, fmt.Errorf("%s: bad pattern %q", file, line)
			}
			patterns = append(patterns, line)
		}
	}
	return patterns, sc.Err()
}

// splitPatterns parses the comma-separated --exclude value.
func splitPatterns(s string) ([]string, error) {
	var patterns []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			if _, err := path.Match(p, ""); err != nil {
				return nil, fmt.Errorf("--exclude: bad pattern %q", p)
			}
			patterns = append(patterns, p)
		}
	}
	return patterns, nil
}

func matchAny(patterns []string, name string) bool {
	for _, p := range patterns {
		if ok, _ := path.Match(p, name); ok {
			return true
		}
	}
	return false
}

func countTrue(flags ...bool) int {
	n := 0
	for _, f := range flags {
		if f {
			n++
		}
	}
	return n
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "app-cleaner:", err)
	os.Exit(1)
}
