// Package model holds the types shared between package sources, usage
// collectors, the analyzer and the reporters.
package model

import (
	"fmt"
	"strconv"
	"time"
)

type Source string

const (
	APT     Source = "apt"
	Snap    Source = "snap"
	Flatpak Source = "flatpak"
)

type Confidence int

const (
	Low Confidence = iota + 1
	Medium
	High
)

func (c Confidence) String() string {
	switch c {
	case High:
		return "high"
	case Medium:
		return "medium"
	case Low:
		return "low"
	}
	return "-"
}

// ParseConfidence accepts "low", "medium" or "high".
func ParseConfidence(s string) (Confidence, error) {
	for _, c := range []Confidence{Low, Medium, High} {
		if s == c.String() {
			return c, nil
		}
	}
	return 0, fmt.Errorf("invalid confidence %q: want low, medium or high", s)
}

func (c Confidence) MarshalText() ([]byte, error) { return []byte(c.String()), nil }

// Signal is one piece of evidence about when a package was last used.
//
// Every signal means "no use is known after Time". When IsUse is true the
// package was actually used at Time; when false, Time is only the start of
// the observation window (for example a file written by an install or
// upgrade and not read since).
type Signal struct {
	Kind       string     `json:"kind"`
	Time       time.Time  `json:"time"`
	IsUse      bool       `json:"is_use"`
	Detail     string     `json:"detail"`
	Confidence Confidence `json:"confidence"`
}

type Package struct {
	Source  Source `json:"source"`
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	// Scope is source specific: the flatpak installation ("system"/"user").
	Scope string `json:"scope,omitempty"`

	Executables []string `json:"-"`
	// Commands are extra command names that launch the package, beyond the
	// basenames of Executables (e.g. snap and flatpak launchers).
	Commands []string `json:"-"`
	// Files are non-documentation files, used when there are no executables.
	Files []string `json:"-"`
	Units []string `json:"units,omitempty"`
	// DesktopIDs are .desktop basenames without the extension.
	DesktopIDs []string `json:"-"`
	// DataDirs are per-user directories the app writes to when it runs.
	DataDirs []string `json:"-"`
	// AutoDeps are auto-installed packages that would be autoremoved along
	// with this one; their files count as this package's usage.
	AutoDeps []string `json:"auto_deps,omitempty"`
	// InstalledAt is when the package was installed, if the source knows.
	InstalledAt time.Time `json:"installed_at,omitempty"`

	// Runtime marks shared runtimes (snap bases, content snaps) that are
	// judged only by whether anything still depends on them.
	Runtime bool `json:"runtime,omitempty"`

	Protected     string   `json:"protected,omitempty"`
	RequiredBy    []string `json:"required_by,omitempty"`
	RecommendedBy []string `json:"recommended_by,omitempty"`

	Signals []Signal `json:"signals,omitempty"`
}

func (p *Package) AddSignal(s Signal) { p.Signals = append(p.Signals, s) }

type Verdict string

const (
	Remove    Verdict = "remove"
	InUse     Verdict = "in-use"
	Used      Verdict = "used"
	Required  Verdict = "required"
	Protected Verdict = "protected"
	TooNew    Verdict = "too-new"
	Unknown   Verdict = "unknown"
)

type Result struct {
	Package    *Package   `json:"package"`
	Verdict    Verdict    `json:"verdict"`
	LastUsed   time.Time  `json:"last_used,omitempty"`
	UnusedFor  Duration   `json:"unused_for_days"`
	Confidence Confidence `json:"confidence,omitempty"`
	Reason     string     `json:"reason"`
	Warnings   []string   `json:"warnings,omitempty"`
}

// Duration marshals to JSON as whole days.
type Duration time.Duration

func (d Duration) Days() int { return int(time.Duration(d).Hours() / 24) }

func (d Duration) MarshalJSON() ([]byte, error) {
	return []byte(strconv.Itoa(d.Days())), nil
}
