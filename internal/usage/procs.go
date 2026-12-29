package usage

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cjbarker/app-cleaner/internal/model"
)

// AddRunning marks packages with a process running now. Processes are
// matched by executable path, by script path (argv[1] of interpreters) and
// by the snap/flatpak scope in their cgroup.
func AddRunning(ix *Index, now time.Time) {
	marked := map[*model.Package]bool{}
	mark := func(p *model.Package, detail string) {
		if p == nil || marked[p] {
			return
		}
		marked[p] = true
		p.AddSignal(model.Signal{Kind: "running", Time: now, IsUse: true, Detail: detail, Confidence: model.High})
	}
	procs, _ := filepath.Glob("/proc/[0-9]*")
	for _, dir := range procs {
		if exe, err := os.Readlink(dir + "/exe"); err == nil {
			mark(ix.Path(strings.TrimSuffix(exe, " (deleted)")), "running: "+exe)
		}
		if cmdline, err := os.ReadFile(dir + "/cmdline"); err == nil {
			args := strings.Split(string(cmdline), "\x00")
			for i := 0; i < len(args) && i < 2; i++ {
				if strings.HasPrefix(args[i], "/") {
					mark(ix.Path(args[i]), "running: "+args[i])
				}
			}
		}
		if cg, err := os.ReadFile(dir + "/cgroup"); err == nil {
			if src, name := scopeFromCgroup(string(cg)); name != "" {
				if src == model.Snap {
					mark(ix.Snap(name), "running: snap "+name)
				} else {
					mark(ix.Flatpak(name), "running: flatpak "+name)
				}
			}
		}
	}
}

// scopeFromCgroup recognizes the systemd scopes snapd and flatpak start
// apps in: "snap.<name>.<app>-<uuid>.scope" and "app-flatpak-<id>-<n>.scope".
func scopeFromCgroup(cg string) (model.Source, string) {
	for _, part := range strings.Split(strings.TrimSpace(cg), "/") {
		if rest, ok := strings.CutPrefix(part, "snap."); ok {
			name, _, _ := strings.Cut(rest, ".")
			return model.Snap, name
		}
		if rest, ok := strings.CutPrefix(part, "app-flatpak-"); ok {
			if i := strings.LastIndexByte(rest, '-'); i > 0 {
				return model.Flatpak, rest[:i]
			}
		}
	}
	return "", ""
}
