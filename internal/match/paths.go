package match

import (
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// Paths matches slash-separated paths against groups of doublestar globs. It
// looks up the components of a path to pick the few globs that could match, and
// leaves the decision to doublestar. It is safe for concurrent use.
type Paths struct {
	groups int
	// byName and byPrefix index globs by a component that a matching path must
	// contain in full, or must start a component with.
	byName   map[string][]groupGlob
	byPrefix []prefixGlob
	// unfiltered lists the globs without such a component.
	unfiltered []groupGlob
}

type groupGlob struct {
	glob  string
	group int
}

type prefixGlob struct {
	prefix string
	groupGlob
}

// NewPaths indexes groups[i] as the globs of group i.
func NewPaths(groups [][]string) *Paths {
	p := &Paths{groups: len(groups), byName: map[string][]groupGlob{}}
	for g, globs := range groups {
		for _, glob := range globs {
			gg := groupGlob{glob: glob, group: g}
			name, prefix := globKey(glob)
			switch {
			case name != "":
				p.byName[name] = append(p.byName[name], gg)
			case prefix != "":
				p.byPrefix = append(p.byPrefix, prefixGlob{prefix: prefix, groupGlob: gg})
			default:
				p.unfiltered = append(p.unfiltered, gg)
			}
		}
	}
	return p
}

// globKey returns the longest component of glob without wildcards, or else the
// longest literal start of a component.
func globKey(glob string) (name, prefix string) {
	if strings.ContainsAny(glob, `{[\`) {
		return "", "" // alternatives and classes may hold a slash
	}
	for part := range strings.SplitSeq(glob, "/") {
		i := strings.IndexAny(part, "*?")
		switch {
		case i < 0 && len(part) > len(name):
			name = part
		case i > len(prefix):
			prefix = part[:i]
		}
	}
	return name, prefix
}

// Find returns the groups with a glob that matches rel, in ascending order.
func (p *Paths) Find(rel string) []int {
	var matched []bool
	count := 0
	try := func(g groupGlob) {
		if matched != nil && matched[g.group] {
			return
		}
		// Match, not PathMatch: rel is slash-separated on every platform.
		if ok, err := doublestar.Match(g.glob, rel); err == nil && ok {
			if matched == nil {
				matched = make([]bool, p.groups)
			}
			matched[g.group] = true
			count++
		}
	}
	for part := range strings.SplitSeq(rel, "/") {
		for _, g := range p.byName[part] {
			try(g)
		}
		for _, g := range p.byPrefix {
			if strings.HasPrefix(part, g.prefix) {
				try(g.groupGlob)
			}
		}
	}
	for _, g := range p.unfiltered {
		try(g)
	}
	if count == 0 {
		return nil
	}
	out := make([]int, 0, count)
	for g, ok := range matched {
		if ok {
			out = append(out, g)
		}
	}
	return out
}
