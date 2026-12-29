package snap

import (
	"reflect"
	"strings"
	"testing"
)

const yaml = `name: demo
version: 1.0
base: core24
apps:
  demo:
    command: bin/demo
    plugs:
    - network
  agent:
    command: bin/agent
    daemon: simple
  tray:
    daemon: simple
    daemon-scope: user
plugs:
  gtk-3-themes:
    interface: content
    default-provider: gtk-common-themes
  gnome:
    default-provider: gnome-46-2404:gnome-46-2404
slots:
  demo-content:
    interface: content
`

func TestParseMeta(t *testing.T) {
	m, err := parseMeta(strings.NewReader(yaml))
	if err != nil {
		t.Fatal(err)
	}
	if m.Base != "core24" || m.Type != "" {
		t.Errorf("base/type = %q/%q", m.Base, m.Type)
	}
	if !reflect.DeepEqual(m.Apps, []string{"demo", "agent", "tray"}) {
		t.Errorf("apps = %v", m.Apps)
	}
	if !reflect.DeepEqual(m.Daemons, []string{"agent"}) {
		t.Errorf("daemons = %v (user-scope daemons must be skipped)", m.Daemons)
	}
	if !reflect.DeepEqual(m.Providers, []string{"gnome-46-2404", "gtk-common-themes"}) {
		t.Errorf("providers = %v", m.Providers)
	}
	if !m.Content {
		t.Error("content slot not detected")
	}
}
