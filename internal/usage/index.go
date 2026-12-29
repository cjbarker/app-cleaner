// Package usage gathers evidence of when packages were last used and
// attaches it to them as signals.
package usage

import (
	"path/filepath"
	"strings"

	"github.com/cjbarker/app-cleaner/internal/model"
)

// Index looks packages up by the identifiers that usage evidence refers to.
type Index struct {
	byPath    map[string]*model.Package
	byCommand map[string]*model.Package
	byDesktop map[string]*model.Package
	bySource  map[model.Source]map[string]*model.Package
}

func NewIndex(pkgs []*model.Package) *Index {
	ix := &Index{
		byPath:    map[string]*model.Package{},
		byCommand: map[string]*model.Package{},
		byDesktop: map[string]*model.Package{},
		bySource:  map[model.Source]map[string]*model.Package{},
	}
	for _, p := range pkgs {
		for _, e := range p.Executables {
			ix.byPath[e] = p
			ix.byCommand[filepath.Base(e)] = p
		}
		for _, c := range p.Commands {
			ix.byCommand[c] = p
		}
		for _, d := range p.DesktopIDs {
			ix.byDesktop[strings.ToLower(d)] = p
		}
		if ix.bySource[p.Source] == nil {
			ix.bySource[p.Source] = map[string]*model.Package{}
		}
		ix.bySource[p.Source][p.Name] = p
	}
	return ix
}

func (ix *Index) Path(p string) *model.Package     { return ix.byPath[p] }
func (ix *Index) Command(c string) *model.Package  { return ix.byCommand[c] }
func (ix *Index) Desktop(id string) *model.Package { return ix.byDesktop[strings.ToLower(id)] }
func (ix *Index) Snap(name string) *model.Package  { return ix.bySource[model.Snap][name] }
func (ix *Index) Flatpak(id string) *model.Package { return ix.bySource[model.Flatpak][id] }
