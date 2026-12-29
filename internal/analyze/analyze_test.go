package analyze

import (
	"testing"
	"time"

	"github.com/cjbarker/app-cleaner/internal/model"
)

var now = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

func daysAgo(n int) time.Time { return now.Add(-time.Duration(n) * 24 * time.Hour) }

func use(n int) model.Signal {
	return model.Signal{Kind: "exec-atime", Time: daysAgo(n), IsUse: true, Confidence: model.High}
}

func written(n int) model.Signal {
	return model.Signal{Kind: "exec-atime", Time: daysAgo(n), Confidence: model.High}
}

func verdicts(pkgs []*model.Package, opts Options) map[string]model.Result {
	out := map[string]model.Result{}
	for _, r := range Analyze(pkgs, opts) {
		out[r.Package.Name] = r
	}
	return out
}

func TestVerdicts(t *testing.T) {
	pkgs := []*model.Package{
		{Source: model.APT, Name: "old", Signals: []model.Signal{use(400)}},
		{Source: model.APT, Name: "recent", Signals: []model.Signal{use(10)}},
		{Source: model.APT, Name: "upgraded", Signals: []model.Signal{written(5)}},
		{Source: model.APT, Name: "stale-upgrade", Signals: []model.Signal{written(200)}},
		{Source: model.APT, Name: "running", Signals: []model.Signal{use(400), {Kind: "running", Time: now, IsUse: true}}},
		{Source: model.APT, Name: "core", Protected: "essential package", Signals: []model.Signal{use(400)}},
		{Source: model.APT, Name: "kept", Signals: []model.Signal{use(400)}},
		{Source: model.APT, Name: "lib", RequiredBy: []string{"recent"}, Signals: []model.Signal{use(400)}},
		{Source: model.APT, Name: "libchain", RequiredBy: []string{"old"}, Signals: []model.Signal{use(400)}},
		{Source: model.APT, Name: "nothing"},
		{Source: model.Flatpak, Name: "org.never.Run", InstalledAt: daysAgo(300)},
		{Source: model.Snap, Name: "core18", Runtime: true},
		{Source: model.Snap, Name: "gnome-46", Runtime: true, RequiredBy: []string{"app"}},
		{Source: model.Snap, Name: "app", Signals: []model.Signal{{Kind: "data-dir", Time: daysAgo(5), IsUse: true, Confidence: model.Medium}}},
	}
	got := verdicts(pkgs, Options{
		Threshold: 90 * 24 * time.Hour, Now: now, AllHomes: true,
		Keep: func(n string) string {
			if n == "kept" {
				return "in keep list"
			}
			return ""
		},
	})
	want := map[string]model.Verdict{
		"old": model.Remove, "recent": model.Used, "upgraded": model.TooNew,
		"stale-upgrade": model.Remove, "running": model.InUse, "core": model.Protected,
		"kept": model.Protected, "lib": model.Required, "libchain": model.Remove,
		"nothing": model.Unknown, "org.never.Run": model.Remove,
		"core18": model.Remove, "gnome-46": model.Required, "app": model.Used,
	}
	for name, v := range want {
		if got[name].Verdict != v {
			t.Errorf("%s: verdict %s (%s), want %s", name, got[name].Verdict, got[name].Reason, v)
		}
	}
	if c := got["org.never.Run"].Confidence; c != model.Medium {
		t.Errorf("never-run flatpak confidence = %s, want medium", c)
	}
	if d := got["old"].UnusedFor.Days(); d != 400 {
		t.Errorf("old unused for %d days", d)
	}
}

func TestNonRootLowersSnapConfidence(t *testing.T) {
	pkgs := []*model.Package{{Source: model.Flatpak, Name: "x", InstalledAt: daysAgo(300)}}
	if c := verdicts(pkgs, Options{Threshold: 90 * 24 * time.Hour, Now: now})["x"].Confidence; c != model.Low {
		t.Errorf("confidence = %s, want low", c)
	}
}
