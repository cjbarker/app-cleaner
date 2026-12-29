package apt

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseRelations(t *testing.T) {
	got := parseRelations("libc6 (>= 2.34), default-dbus-system-bus | dbus-system-bus, python3:any, foo [amd64]")
	want := [][]string{{"libc6"}, {"default-dbus-system-bus", "dbus-system-bus"}, {"python3"}, {"foo"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if parseRelations("") != nil {
		t.Fatal("empty field should give no groups")
	}
}

const sample = "app\tapp\tinstalled\tno\toptional\t1.0\t\tlibx, viewer-a | viewer-b\tsuggested-tool\t\n" +
	"libx\tlibx\tinstalled\tno\toptional\t1.0\t\t\t\t\n" +
	"viewer-a\tviewer-a\tinstalled\tno\toptional\t1.0\t\t\t\t\n" +
	"viewer-b\tviewer-b\tinstalled\tno\toptional\t1.0\t\t\t\t\n" +
	"suggested-tool\tsuggested-tool\tinstalled\tno\toptional\t1.0\t\t\t\t\n" +
	"mailer\tmailer\tinstalled\tno\toptional\t1.0\t\t\t\tmail-transport-agent\n" +
	"cron\tcron\tinstalled\tno\timportant\t1.0\t\tmail-transport-agent\t\t\n" +
	"gone\tgone\tconfig-files\tno\toptional\t1.0\t\t\t\t\n" +
	"meta\tmeta\tinstalled\tno\toptional\t1.0\t\tapp\t\t\n"

func TestReverseDeps(t *testing.T) {
	pkgs, err := parseDpkgQuery(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	g := newGraph(pkgs)
	if _, ok := g.pkgs["gone"]; ok {
		t.Fatal("non-installed packages must be ignored")
	}
	hard, soft := g.reverseDeps()

	if !reflect.DeepEqual(hard["libx"], []string{"app"}) {
		t.Errorf("libx hard rdeps = %v", hard["libx"])
	}
	// Either viewer satisfies app, so neither blocks removal.
	if hard["viewer-a"] != nil || hard["viewer-b"] != nil {
		t.Errorf("alternatives should not be hard rdeps: %v %v", hard["viewer-a"], hard["viewer-b"])
	}
	// The only provider of a virtual package is hard-required.
	if !reflect.DeepEqual(hard["mailer"], []string{"cron"}) {
		t.Errorf("mailer hard rdeps = %v", hard["mailer"])
	}
	if !reflect.DeepEqual(soft["suggested-tool"], []string{"app"}) {
		t.Errorf("suggested-tool soft rdeps = %v", soft["suggested-tool"])
	}

	c := g.closure([]string{"meta"})
	for _, n := range []string{"meta", "app", "libx", "viewer-a", "viewer-b"} {
		if c[n] != "meta" {
			t.Errorf("closure missing %s", n)
		}
	}
	if _, ok := c["suggested-tool"]; ok {
		t.Error("closure must not follow Recommends")
	}
}

func TestExclusiveDeps(t *testing.T) {
	const deps = "meta\tmeta\tinstalled\tno\toptional\t1\t\ttool-a, shared\t\t\n" +
		"other\tother\tinstalled\tno\toptional\t1\t\tshared\t\t\n" +
		"tool-a\ttool-a\tinstalled\tno\toptional\t1\t\tlib-a\textra\t\n" +
		"lib-a\tlib-a\tinstalled\tno\toptional\t1\t\t\t\t\n" +
		"extra\textra\tinstalled\tno\toptional\t1\t\t\t\t\n" +
		"shared\tshared\tinstalled\tno\toptional\t1\t\t\t\t\n"
	pkgs, _ := parseDpkgQuery(strings.NewReader(deps))
	g := newGraph(pkgs)
	got := g.exclusiveDeps("meta", map[string]bool{"meta": true, "other": true})
	if !reflect.DeepEqual(got, []string{"extra", "lib-a", "tool-a"}) {
		t.Fatalf("got %v", got)
	}
}

func TestParseSimulation(t *testing.T) {
	out := "NOTE: This is only a simulation!\nRemv app [1.0]\nRemv libx [1.0]\nInst other\n"
	if got := parseSimulation(strings.NewReader(out)); !reflect.DeepEqual(got, []string{"app", "libx"}) {
		t.Fatalf("got %v", got)
	}
}

func TestClassify(t *testing.T) {
	var pkg classified
	for _, f := range []string{
		"/usr", "/usr/bin", "/usr/bin/app", "/usr/libexec/app/helper",
		"/usr/share/doc/app/copyright", "/usr/share/applications/org.app.desktop",
		"/usr/lib/systemd/system/app.service", "/usr/lib/systemd/system/app@.service",
		"/lib/systemd/system/app.timer", "/usr/lib/app/data.bin",
	} {
		pkg.add(f)
	}
	if !reflect.DeepEqual(pkg.execs, []string{"/usr/bin/app", "/usr/libexec/app/helper"}) {
		t.Errorf("execs = %v", pkg.execs)
	}
	if !reflect.DeepEqual(pkg.units, []string{"app.service", "app.timer"}) {
		t.Errorf("units = %v", pkg.units)
	}
	if !reflect.DeepEqual(pkg.desktop, []string{"org.app"}) {
		t.Errorf("desktop = %v", pkg.desktop)
	}
	for _, f := range pkg.files {
		if strings.HasPrefix(f, "/usr/share/doc/") {
			t.Errorf("doc file kept: %s", f)
		}
	}
}
