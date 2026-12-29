// Package analyze turns packages and their usage signals into verdicts.
package analyze

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cjbarker/app-cleaner/internal/duration"
	"github.com/cjbarker/app-cleaner/internal/model"
)

type Options struct {
	Threshold time.Duration
	Now       time.Time
	// Keep returns why the user asked to never remove a package, or "".
	Keep func(name string) string
	// AllHomes is true when every user's home was scanned (running as root).
	AllHomes bool
}

func Analyze(pkgs []*model.Package, o Options) []model.Result {
	results := make([]model.Result, len(pkgs))
	for i, p := range pkgs {
		if o.Keep != nil {
			if reason := o.Keep(p.Name); reason != "" {
				p.Protected = reason
			}
		}
		results[i] = judge(p, o)
	}
	promoteRemovableDeps(results)
	sort.SliceStable(results, func(i, j int) bool {
		a, b := results[i], results[j]
		if rank(a.Verdict) != rank(b.Verdict) {
			return rank(a.Verdict) < rank(b.Verdict)
		}
		if a.UnusedFor != b.UnusedFor {
			return a.UnusedFor > b.UnusedFor
		}
		return a.Package.Name < b.Package.Name
	})
	return results
}

var order = []model.Verdict{model.Remove, model.Unknown, model.TooNew, model.Required, model.Used, model.InUse, model.Protected}

func rank(v model.Verdict) int {
	for i, o := range order {
		if o == v {
			return i
		}
	}
	return len(order)
}

func judge(p *model.Package, o Options) model.Result {
	r := model.Result{Package: p}
	if len(p.RecommendedBy) > 0 {
		r.Warnings = append(r.Warnings, "recommended by "+list(p.RecommendedBy))
	}
	if p.Protected != "" {
		r.Verdict, r.Reason = model.Protected, p.Protected
		return r
	}
	if p.Runtime {
		if len(p.RequiredBy) > 0 {
			r.Verdict, r.Reason = model.Required, "shared runtime used by "+list(p.RequiredBy)
		} else {
			r.Verdict, r.Confidence, r.Reason = model.Remove, model.High, "shared runtime no installed snap uses"
		}
		return r
	}

	var latest, lastUse *model.Signal
	for i := range p.Signals {
		s := &p.Signals[i]
		if s.Kind == "running" {
			r.Verdict, r.LastUsed, r.Reason = model.InUse, s.Time, s.Detail
			return r
		}
		if latest == nil || s.Time.After(latest.Time) {
			latest = s
		}
		if s.IsUse && (lastUse == nil || s.Time.After(lastUse.Time)) {
			lastUse = s
		}
	}
	if lastUse != nil {
		r.LastUsed = lastUse.Time
	}

	var since time.Time
	switch {
	case latest != nil:
		since, r.Confidence = latest.Time, latest.Confidence
	case !p.InstalledAt.IsZero():
		// No trace of use at all. Snap and flatpak apps create their data
		// directory on first run, so a missing one is meaningful evidence.
		since, r.Confidence = p.InstalledAt, model.Low
		if p.Source != model.APT {
			r.Confidence = model.Medium
		}
	default:
		r.Verdict, r.Reason = model.Unknown, "no usage evidence found"
		return r
	}
	if p.Source != model.APT && !o.AllHomes && r.Confidence > model.Low {
		r.Confidence-- // other users' data directories weren't checked
	}
	r.UnusedFor = model.Duration(o.Now.Sub(since))
	ago := duration.Days(o.Now.Sub(since))

	if o.Now.Sub(since) < o.Threshold {
		if latest != nil && latest.IsUse {
			r.Verdict, r.Reason = model.Used, fmt.Sprintf("used %s ago (%s)", ago, latest.Detail)
		} else {
			r.Verdict, r.Reason = model.TooNew, fmt.Sprintf("installed or updated %s ago, unused since; not enough history", ago)
			if lastUse != nil {
				r.Reason += "; last known use " + lastUse.Time.Format("2006-01-02")
			}
		}
		return r
	}
	switch {
	case latest == nil:
		r.Reason = fmt.Sprintf("never used since installed %s ago", ago)
	case latest.IsUse:
		r.Reason = fmt.Sprintf("last used %s ago (%s)", ago, latest.Detail)
	default:
		r.Reason = fmt.Sprintf("not used since installed or updated %s ago", ago)
	}
	if len(p.RequiredBy) > 0 {
		r.Verdict = model.Required
		r.Reason = "unused, but required by " + list(p.RequiredBy)
		return r
	}
	r.Verdict = model.Remove
	return r
}

// promoteRemovableDeps turns unused "required" packages and runtimes into
// removal candidates when everything requiring them is itself being removed. It repeats until nothing changes, so chains resolve.
func promoteRemovableDeps(results []model.Result) {
	for changed := true; changed; {
		changed = false
		removing := map[string]model.Result{}
		for _, r := range results {
			if r.Verdict == model.Remove {
				removing[key(r.Package.Source, r.Package.Name)] = r
			}
		}
		for i := range results {
			r := &results[i]
			if r.Verdict != model.Required || len(r.Package.RequiredBy) == 0 {
				continue
			}
			all := true
			conf := model.High
			for _, by := range r.Package.RequiredBy {
				rr, ok := removing[key(r.Package.Source, by)]
				all = all && ok
				conf = min(conf, rr.Confidence)
			}
			if all {
				if r.Package.Runtime || conf < r.Confidence {
					r.Confidence = conf
				}
				r.Verdict = model.Remove
				r.Reason = "only required by removal candidates " + list(r.Package.RequiredBy)
				changed = true
			}
		}
	}
}

// key identifies a package within its source; apt architecture qualifiers
// are dropped because dependencies name packages without them.
func key(src model.Source, name string) string {
	n, _, _ := strings.Cut(name, ":")
	return string(src) + "/" + n
}

// list joins names for a reason string, eliding long lists.
func list(names []string) string {
	const show = 4
	if len(names) <= show+1 {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:show], ", "), len(names)-show)
}
