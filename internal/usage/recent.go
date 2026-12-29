package usage

import (
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cjbarker/app-cleaner/internal/model"
)

// launch is one application entry from recently-used.xbel: an app that
// opened a file at a given time.
type launch struct {
	Name string `xml:"name,attr"`
	Exec string `xml:"exec,attr"`
	When string `xml:"modified,attr"`
}

type xbel struct {
	Bookmarks []struct {
		Apps []launch `xml:"info>metadata>applications>application"`
	} `xml:"bookmark"`
}

func parseXBEL(r io.Reader) ([]launch, error) {
	var doc xbel
	if err := xml.NewDecoder(r).Decode(&doc); err != nil {
		return nil, err
	}
	var out []launch
	for _, b := range doc.Bookmarks {
		out = append(out, b.Apps...)
	}
	return out, nil
}

// execCommand returns the command an xbel exec string launches, e.g.
// "'/usr/bin/vlc --started-from-file %U'" -> "vlc", and for
// "flatpak run org.foo.Bar %U" the app id "org.foo.Bar".
func execCommand(exec string) string {
	fields := strings.Fields(strings.Trim(exec, `'"`))
	for len(fields) > 0 && (fields[0] == "env" || strings.Contains(fields[0], "=")) {
		fields = fields[1:]
	}
	if len(fields) == 0 {
		return ""
	}
	cmd := filepath.Base(fields[0])
	if cmd == "flatpak" {
		for _, f := range fields[1:] {
			if f != "run" && !strings.HasPrefix(f, "-") {
				return f
			}
		}
	}
	return cmd
}

// AddRecentFiles reads each home's GTK recently-used list and records the
// latest time each package's app opened a file.
func AddRecentFiles(ix *Index, homes []string) {
	latest := map[*model.Package]launch{}
	latestAt := map[*model.Package]time.Time{}
	for _, h := range homes {
		f, err := os.Open(filepath.Join(h, ".local/share/recently-used.xbel"))
		if err != nil {
			continue
		}
		launches, err := parseXBEL(f)
		f.Close()
		if err != nil {
			continue
		}
		for _, l := range launches {
			t, err := time.Parse(time.RFC3339Nano, l.When)
			if err != nil {
				continue
			}
			p := ix.Command(execCommand(l.Exec))
			if p == nil {
				p = ix.Desktop(l.Name)
			}
			if p != nil && t.After(latestAt[p]) {
				latest[p], latestAt[p] = l, t
			}
		}
	}
	for p, l := range latest {
		p.AddSignal(model.Signal{
			Kind: "recent-files", Time: latestAt[p], IsUse: true,
			Detail: "opened a file via " + execCommand(l.Exec), Confidence: model.High,
		})
	}
}
