// Package report renders analysis results as a table, JSON or a removal
// script.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/cjbarker/app-cleaner/internal/duration"
	"github.com/cjbarker/app-cleaner/internal/model"
)

type Report struct {
	GeneratedAt   time.Time      `json:"generated_at"`
	ThresholdDays int            `json:"threshold_days"`
	Warnings      []string       `json:"warnings,omitempty"`
	Results       []model.Result `json:"results"`
	// AlsoAutoremoved lists auto-installed apt packages that removing the
	// apt candidates would free up.
	AlsoAutoremoved []string `json:"also_autoremoved,omitempty"`
	// Hidden counts removal candidates dropped by DropBelow.
	Hidden int `json:"hidden_below_min_confidence,omitempty"`
}

// DropBelow removes removal candidates with confidence under min from the
// report. Packages promoted because only other candidates need them never
// have higher confidence than those candidates, so dropping a candidate also
// drops the dependencies whose removal would take it with them.
func (r *Report) DropBelow(min model.Confidence) {
	kept := r.Results[:0]
	for _, res := range r.Results {
		if res.Verdict == model.Remove && res.Confidence < min {
			r.Hidden++
			continue
		}
		kept = append(kept, res)
	}
	r.Results = kept
}

// List writes one tab-separated line per removal candidate, with no header,
// for grep, awk or cut: source, name, scope, confidence, days unused, reason.
// Empty fields are "-".
func (r *Report) List(w io.Writer) {
	for _, res := range r.Removals() {
		unused := "-"
		if res.UnusedFor > 0 {
			unused = strconv.Itoa(res.UnusedFor.Days())
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", res.Package.Source, res.Package.Name,
			dash(res.Package.Scope), res.Confidence, unused, res.Reason)
	}
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func (r *Report) Removals() []model.Result {
	var out []model.Result
	for _, res := range r.Results {
		if res.Verdict == model.Remove {
			out = append(out, res)
		}
	}
	return out
}

func (r *Report) JSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

// Text writes a human-readable report. With all set, packages of every
// verdict are listed; otherwise only removal candidates. With verbose set,
// each package's evidence is listed under it.
func (r *Report) Text(w io.Writer, all, verbose bool) {
	for _, warn := range r.Warnings {
		fmt.Fprintf(w, "warning: %s\n", warn)
	}
	if len(r.Warnings) > 0 {
		fmt.Fprintln(w)
	}

	counts := map[model.Verdict]int{}
	for _, res := range r.Results {
		counts[res.Verdict]++
	}

	removals := r.Removals()
	if len(removals) == 0 {
		fmt.Fprintf(w, "No packages unused for %dd or more.\n", r.ThresholdDays)
	} else {
		fmt.Fprintf(w, "Recommended for removal (unused %dd or more):\n\n", r.ThresholdDays)
		table(w, removals, verbose)
	}
	if len(r.AlsoAutoremoved) > 0 {
		fmt.Fprintf(w, "\nRemoving the apt packages above would also autoremove %d dependencies:\n  %s\n",
			len(r.AlsoAutoremoved), wrap(strings.Join(r.AlsoAutoremoved, " "), 76, "  "))
	}

	if all {
		for _, v := range []model.Verdict{model.Unknown, model.TooNew, model.Required, model.Used, model.InUse, model.Protected} {
			var group []model.Result
			for _, res := range r.Results {
				if res.Verdict == v {
					group = append(group, res)
				}
			}
			if len(group) > 0 {
				fmt.Fprintf(w, "\n%s (%d):\n\n", strings.ToUpper(string(v)), len(group))
				table(w, group, verbose)
			}
		}
	}

	var parts []string
	for _, v := range []model.Verdict{model.Remove, model.Unknown, model.TooNew, model.Required, model.Used, model.InUse, model.Protected} {
		if counts[v] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[v], v))
		}
	}
	fmt.Fprintf(w, "\nSummary: %d packages checked: %s.\n", len(r.Results)+r.Hidden, strings.Join(parts, ", "))
	if r.Hidden > 0 {
		fmt.Fprintf(w, "%d more removal candidates are below --min-confidence.\n", r.Hidden)
	}
	if !all {
		fmt.Fprintln(w, "Run with --all to see every package, --script to generate a removal script.")
	}
}

func table(w io.Writer, rows []model.Result, verbose bool) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tSOURCE\tUNUSED\tLAST USED\tCONF\tREASON")
	for _, r := range rows {
		unused := "-"
		if r.UnusedFor > 0 {
			unused = duration.Days(time.Duration(r.UnusedFor))
		}
		last := "never seen"
		if r.Package.Runtime {
			last = "-"
		} else if !r.LastUsed.IsZero() {
			last = r.LastUsed.Format("2006-01-02")
		}
		reason := r.Reason
		if len(r.Warnings) > 0 {
			reason += "; " + strings.Join(r.Warnings, "; ")
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", r.Package.Name, r.Package.Source, unused, last, r.Confidence, reason)
		if verbose {
			sigs := append([]model.Signal{}, r.Package.Signals...)
			sort.Slice(sigs, func(i, j int) bool { return sigs[i].Time.After(sigs[j].Time) })
			for _, s := range sigs {
				use := "bound"
				if s.IsUse {
					use = "use"
				}
				fmt.Fprintf(tw, "  · %s\t\t\t%s\t%s\t%s: %s\n", s.Kind, s.Time.Format("2006-01-02"), use, s.Confidence, s.Detail)
			}
		}
	}
	tw.Flush()
}

// Script writes a shell script that removes every candidate, one command
// per package so lines can be deleted before running it. Each command reads
// from /dev/tty so the script can be piped into sh: otherwise apt's
// confirmation prompt would read the rest of the script as its answer.
func (r *Report) Script(w io.Writer) {
	fmt.Fprintf(w, "#!/bin/sh\n# Generated by app-cleaner on %s for packages unused %dd or more.\n",
		r.GeneratedAt.Format("2006-01-02 15:04"), r.ThresholdDays)
	fmt.Fprintln(w, "# Review every line before running. Delete lines for anything you want to keep.")
	fmt.Fprintln(w, "# Run it from a terminal, saved or piped: app-cleaner --script | sh")
	fmt.Fprintln(w, "set -e")
	removals := r.Removals()
	if len(removals) == 0 {
		fmt.Fprintln(w, "# Nothing to remove.")
		return
	}
	fmt.Fprintln(w, `if ! (: </dev/tty) 2>/dev/null; then echo "app-cleaner: run this from a terminal so removals can be confirmed" >&2; exit 1; fi`)
	bySource := map[model.Source][]model.Result{}
	for _, res := range removals {
		bySource[res.Package.Source] = append(bySource[res.Package.Source], res)
	}
	if rs := bySource[model.APT]; len(rs) > 0 {
		fmt.Fprintln(w, "\n# apt packages")
		for _, res := range rs {
			command(w, "sudo apt-get remove "+res.Package.Name, comment(res))
		}
		command(w, "sudo apt-get autoremove", "")
	}
	if rs := bySource[model.Snap]; len(rs) > 0 {
		fmt.Fprintln(w, "\n# snaps")
		for _, res := range dependentsFirst(rs) {
			command(w, "sudo snap remove "+res.Package.Name, comment(res))
		}
	}
	if rs := bySource[model.Flatpak]; len(rs) > 0 {
		fmt.Fprintln(w, "\n# flatpaks")
		for _, res := range rs {
			if res.Package.Scope == "user" {
				command(w, "flatpak uninstall --user "+res.Package.Name, comment(res))
			} else {
				command(w, "sudo flatpak uninstall --system "+res.Package.Name, comment(res))
			}
		}
		command(w, "flatpak uninstall --unused", "")
	}
}

// command writes one script line that takes its input from the terminal.
func command(w io.Writer, cmd, comment string) {
	if comment != "" {
		comment = "  # " + comment
	}
	fmt.Fprintf(w, "%s </dev/tty%s\n", cmd, comment)
}

// dependentsFirst orders results so each package comes after everything in
// the list that requires it. snapd refuses to remove a base or content snap
// while an installed snap still uses it.
func dependentsFirst(rs []model.Result) []model.Result {
	pending := map[string]bool{}
	for _, r := range rs {
		pending[r.Package.Name] = true
	}
	var out []model.Result
	for len(out) < len(rs) {
		progressed := false
		for _, r := range rs {
			if !pending[r.Package.Name] {
				continue
			}
			ready := true
			for _, by := range r.Package.RequiredBy {
				ready = ready && !pending[by]
			}
			if ready {
				out = append(out, r)
				delete(pending, r.Package.Name)
				progressed = true
			}
		}
		if !progressed { // a dependency cycle; keep the remaining order
			for _, r := range rs {
				if pending[r.Package.Name] {
					out = append(out, r)
					delete(pending, r.Package.Name)
				}
			}
		}
	}
	return out
}

func comment(r model.Result) string {
	return fmt.Sprintf("%s, %s confidence", r.Reason, r.Confidence)
}

func wrap(s string, width int, indent string) string {
	var b strings.Builder
	col := 0
	for i, word := range strings.Fields(s) {
		if i > 0 {
			if col+1+len(word) > width {
				b.WriteString("\n" + indent)
				col = 0
			} else {
				b.WriteByte(' ')
				col++
			}
		}
		b.WriteString(word)
		col += len(word)
	}
	return b.String()
}
