package usage

import (
	"bufio"
	"bytes"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cjbarker/app-cleaner/internal/model"
)

type unitState struct {
	id          string
	activeState string
	lastActive  time.Time // latest of entering or leaving the active state, or last timer trigger
}

// parseShow parses `systemctl show --timestamp=unix` output: one block of
// Key=Value lines per unit, blocks separated by blank lines.
func parseShow(r io.Reader) []unitState {
	var out []unitState
	var cur unitState
	flush := func() {
		if cur.id != "" {
			out = append(out, cur)
		}
		cur = unitState{}
	}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			flush()
			continue
		}
		key, val, _ := strings.Cut(line, "=")
		switch key {
		case "Id":
			cur.id = val
		case "ActiveState":
			cur.activeState = val
		case "ActiveEnterTimestamp", "ActiveExitTimestamp", "LastTriggerUSec":
			if t := parseTimestamp(val); t.After(cur.lastActive) {
				cur.lastActive = t
			}
		}
	}
	flush()
	return out
}

// parseTimestamp handles "@<unix>" (from --timestamp=unix) and the
// "Mon 2006-01-02 15:04:05 MST" form systemctl still uses for some properties.
func parseTimestamp(v string) time.Time {
	if v == "" || v == "n/a" {
		return time.Time{}
	}
	if secs, ok := strings.CutPrefix(v, "@"); ok {
		n, err := strconv.ParseInt(secs, 10, 64)
		if err != nil || n == 0 {
			return time.Time{}
		}
		return time.Unix(n, 0)
	}
	t, err := time.ParseInLocation("Mon 2006-01-02 15:04:05 MST", v, time.Local)
	if err != nil {
		return time.Time{}
	}
	return t
}

// AddUnits records systemd evidence for packages that ship units: a running
// service counts as in use; otherwise the latest activation since boot, and
// (when useJournal is set) the latest journal entry for the unit.
func AddUnits(pkgs []*model.Package, useJournal bool, now time.Time) {
	owner := map[string]*model.Package{}
	var units []string
	for _, p := range pkgs {
		for _, u := range p.Units {
			owner[u] = p
			units = append(units, u)
		}
	}
	if len(units) == 0 {
		return
	}
	args := append([]string{"show", "--timestamp=unix", "-p", "Id,ActiveState,ActiveEnterTimestamp,ActiveExitTimestamp,LastTriggerUSec", "--"}, units...)
	out, err := exec.Command("systemctl", args...).Output()
	if err != nil {
		return
	}
	for _, st := range parseShow(bytes.NewReader(out)) {
		p := owner[st.id]
		if p == nil {
			continue
		}
		isService := strings.HasSuffix(st.id, ".service")
		switch {
		case isService && (st.activeState == "active" || st.activeState == "activating" || st.activeState == "reloading"):
			p.AddSignal(model.Signal{Kind: "running", Time: now, IsUse: true, Detail: st.id + " is running", Confidence: model.High})
		case !st.lastActive.IsZero():
			p.AddSignal(model.Signal{Kind: "service", Time: st.lastActive, IsUse: true, Detail: st.id + " last active", Confidence: model.High})
		}
	}
	if useJournal {
		addJournal(owner)
	}
}

// addJournal looks up the latest journal entry of each service unit, which
// covers activity from before the current boot.
func addJournal(owner map[string]*model.Package) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for unit, p := range owner {
		if !strings.HasSuffix(unit, ".service") {
			continue
		}
		wg.Add(1)
		go func(unit string, p *model.Package) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out, err := exec.Command("journalctl", "-u", unit, "-n", "1", "-q", "--no-pager", "-o", "short-unix").Output()
			if err != nil {
				return
			}
			t := journalTime(string(out))
			if t.IsZero() {
				return
			}
			mu.Lock()
			p.AddSignal(model.Signal{Kind: "journal", Time: t, IsUse: true, Detail: unit + " logged", Confidence: model.High})
			mu.Unlock()
		}(unit, p)
	}
	wg.Wait()
}

// journalTime reads the timestamp of a short-unix journal line,
// e.g. "1798444803.644586 host systemd[1]: Started ...".
func journalTime(line string) time.Time {
	f := strings.Fields(line)
	if len(f) == 0 {
		return time.Time{}
	}
	secs, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(int64(secs), 0)
}
