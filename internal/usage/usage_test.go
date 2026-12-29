package usage

import (
	"strings"
	"testing"
	"time"

	"github.com/cjbarker/app-cleaner/internal/model"
)

func TestExecCommand(t *testing.T) {
	cases := map[string]string{
		"'/usr/bin/vlc --started-from-file %U'":               "vlc",
		"'eog %U'":                                            "eog",
		"env GDK_BACKEND=x11 /usr/bin/foo %f":                 "foo",
		"/usr/bin/flatpak run --branch=stable org.foo.Bar %U": "org.foo.Bar",
		"''": "",
	}
	for in, want := range cases {
		if got := execCommand(in); got != want {
			t.Errorf("execCommand(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseXBEL(t *testing.T) {
	doc := `<?xml version="1.0"?>
<xbel version="1.0" xmlns:bookmark="http://www.freedesktop.org/standards/desktop-bookmarks">
  <bookmark href="file:///a.jpg"><info><metadata owner="http://freedesktop.org">
    <bookmark:applications>
      <bookmark:application name="Image Viewer" exec="&apos;eog %u&apos;" modified="2026-02-13T22:07:19.441275Z" count="1"/>
    </bookmark:applications>
  </metadata></info></bookmark>
</xbel>`
	got, err := parseXBEL(strings.NewReader(doc))
	if err != nil || len(got) != 1 || got[0].Exec != "'eog %u'" || got[0].When != "2026-02-13T22:07:19.441275Z" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestScopeFromCgroup(t *testing.T) {
	cases := []struct {
		cg   string
		src  model.Source
		name string
	}{
		{"0::/user.slice/user-1000.slice/user@1000.service/app.slice/snap.slack.slack-1a2b.scope\n", model.Snap, "slack"},
		{"0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-flatpak-com.bambulab.BambuStudio-12345.scope", model.Flatpak, "com.bambulab.BambuStudio"},
		{"0::/user.slice/user-1000.slice/session-2.scope", "", ""},
	}
	for _, c := range cases {
		src, name := scopeFromCgroup(c.cg)
		if src != c.src || name != c.name {
			t.Errorf("scopeFromCgroup(%q) = %q,%q", c.cg, src, name)
		}
	}
}

func TestParseShow(t *testing.T) {
	out := "Id=cups.service\nActiveState=active\nActiveEnterTimestamp=@1798444803\nActiveExitTimestamp=@1798444800\n\n" +
		"LastTriggerUSec=n/a\nId=apt-daily.timer\nActiveState=active\nActiveEnterTimestamp=\nActiveExitTimestamp=\n"
	got := parseShow(strings.NewReader(out))
	if len(got) != 2 {
		t.Fatalf("got %d units", len(got))
	}
	if got[0].id != "cups.service" || got[0].activeState != "active" || !got[0].lastActive.Equal(time.Unix(1798444803, 0)) {
		t.Errorf("cups = %+v", got[0])
	}
	if got[1].id != "apt-daily.timer" || !got[1].lastActive.IsZero() {
		t.Errorf("timer = %+v", got[1])
	}
}

func TestJournalTime(t *testing.T) {
	if got := journalTime("1798444803.644586 host systemd[1]: Started cups.service\n"); !got.Equal(time.Unix(1798444803, 0)) {
		t.Errorf("got %v", got)
	}
	if !journalTime("").IsZero() {
		t.Error("empty output should give zero time")
	}
}
