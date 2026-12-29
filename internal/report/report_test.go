package report

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/cjbarker/app-cleaner/internal/model"
)

const day = 24 * time.Hour

func sample() *Report {
	res := func(src model.Source, name, scope string, v model.Verdict, c model.Confidence, days int, runtime bool) model.Result {
		return model.Result{
			Package: &model.Package{Source: src, Name: name, Scope: scope, Runtime: runtime},
			Verdict: v, Confidence: c, UnusedFor: model.Duration(time.Duration(days) * day),
			Reason: "reason for " + name,
		}
	}
	r := &Report{
		ThresholdDays: 90,
		Results: []model.Result{
			res(model.Snap, "core18", "", model.Remove, model.High, 0, true),
			res(model.Snap, "gnome-3-28", "", model.Remove, model.High, 0, true),
			res(model.APT, "tree", "", model.Remove, model.High, 191, false),
			res(model.Snap, "reversit", "", model.Remove, model.Medium, 318, false),
			res(model.Flatpak, "org.user.App", "user", model.Remove, model.Medium, 200, false),
			res(model.Flatpak, "org.sys.App", "system", model.Remove, model.Low, 150, false),
			res(model.APT, "vim", "", model.Used, model.High, 1, false),
		},
	}
	// core18 is the base of gnome-3-28, which only reversit uses.
	r.Results[0].Package.RequiredBy = []string{"gnome-3-28", "reversit"}
	r.Results[1].Package.RequiredBy = []string{"reversit"}
	return r
}

func TestDropBelow(t *testing.T) {
	r := sample()
	r.DropBelow(model.Medium)
	if r.Hidden != 1 {
		t.Errorf("hidden = %d, want 1", r.Hidden)
	}
	for _, res := range r.Results {
		if res.Package.Name == "org.sys.App" {
			t.Error("low-confidence candidate kept")
		}
	}
	if len(r.Results) != 6 {
		t.Errorf("non-removal results must be kept: got %d results", len(r.Results))
	}
}

func TestList(t *testing.T) {
	var b bytes.Buffer
	sample().List(&b)
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	if len(lines) != 6 {
		t.Fatalf("got %d lines, want 6 removal candidates:\n%s", len(lines), b.String())
	}
	if lines[2] != "apt\ttree\t-\thigh\t191\treason for tree" {
		t.Errorf("line = %q", lines[2])
	}
	if !strings.HasPrefix(lines[0], "snap\tcore18\t-\thigh\t-\t") {
		t.Errorf("runtime line = %q", lines[0])
	}
	if !strings.HasPrefix(lines[4], "flatpak\torg.user.App\tuser\t") {
		t.Errorf("flatpak line = %q", lines[4])
	}
}

func TestScript(t *testing.T) {
	var b bytes.Buffer
	sample().Script(&b)
	out := b.String()
	for _, want := range []string{
		"#!/bin/sh\n",
		"if ! (: </dev/tty) 2>/dev/null; then",
		"sudo apt-get remove tree </dev/tty  # reason for tree, high confidence\n",
		"sudo apt-get autoremove </dev/tty\n",
		"flatpak uninstall --user org.user.App </dev/tty  #",
		"sudo flatpak uninstall --system org.sys.App </dev/tty  #",
		"flatpak uninstall --unused </dev/tty\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("script missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "vim") {
		t.Error("script removes a package that isn't a removal candidate")
	}
	// snapd refuses to remove a runtime while another snap still uses it.
	app := strings.Index(out, "snap remove reversit <")
	content := strings.Index(out, "snap remove gnome-3-28 <")
	base := strings.Index(out, "snap remove core18 <")
	if !(app < content && content < base) {
		t.Errorf("want reversit, then gnome-3-28, then core18:\n%s", out)
	}
}

func TestScriptNothingToRemove(t *testing.T) {
	var b bytes.Buffer
	(&Report{}).Script(&b)
	if !strings.Contains(b.String(), "# Nothing to remove.") || strings.Contains(b.String(), "sudo") {
		t.Errorf("unexpected script:\n%s", b.String())
	}
}
