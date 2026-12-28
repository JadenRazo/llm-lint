// Package match finds which lines of a text satisfy which rules.
//
// Running every regular expression on every line is what a scan used to spend
// most of its time on. Instead, one pass over the text looks for literals that
// the expressions cannot match without, and only the lines that hold them are
// handed to the expressions that asked for them. The expressions still decide,
// so the result is the same as running all of them on every line.
package match

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"sort"
)

// Hit says that a line satisfies at least one pattern of a group.
type Hit struct {
	Group int
	Line  int // 1-based
	Text  []byte
}

// Lines matches groups of patterns against the lines of a text. It is safe for
// concurrent use.
type Lines struct {
	patterns []linePattern
	groups   int
	// unfiltered lists the patterns without a required literal. They run on
	// every line.
	unfiltered []int
	sets       []literalSet
	search     *automaton
}

type linePattern struct {
	re    *regexp.Regexp
	group int
	need  uint8 // the bits of all its literal sets
}

// literalSet is a set of literals of which a pattern needs one on the line.
type literalSet struct {
	pattern int
	bit     uint8
}

// NewLines compiles groups[i] as the patterns of group i.
func NewLines(groups [][]string) (*Lines, error) {
	l := &Lines{groups: len(groups)}
	owners := map[string][]int{}
	for g, patterns := range groups {
		for _, p := range patterns {
			re, err := regexp.Compile(p)
			if err != nil {
				return nil, fmt.Errorf("invalid regex %q: %w", p, err)
			}
			id := len(l.patterns)

			sets, err := requiredLiterals(p)
			if err != nil {
				return nil, fmt.Errorf("invalid regex %q: %w", p, err)
			}
			if len(sets) == 0 {
				l.unfiltered = append(l.unfiltered, id)
			}
			need := uint8(0)
			for i, literals := range sets {
				set := literalSet{pattern: id, bit: 1 << i}
				need |= set.bit
				for _, lit := range slices.Concat(literals, foldOutliers) {
					if ids := owners[lit]; len(ids) == 0 || ids[len(ids)-1] != len(l.sets) {
						owners[lit] = append(ids, len(l.sets))
					}
				}
				l.sets = append(l.sets, set)
			}
			l.patterns = append(l.patterns, linePattern{re: re, group: g, need: need})
		}
	}
	l.search = newAutomaton(owners)
	return l, nil
}

// Unfiltered returns the patterns that have to run on every line.
func (l *Lines) Unfiltered() []string {
	out := make([]string, 0, len(l.unfiltered))
	for _, id := range l.unfiltered {
		out = append(out, l.patterns[id].re.String())
	}
	return out
}

// Find returns at most one hit per group and line, ordered by group, then line.
// Text aliases data.
func (l *Lines) Find(data []byte) []Hit {
	if len(l.patterns) == 0 || len(data) == 0 {
		return nil
	}
	s := lineSearch{lines: l, data: data, end: -1}
	if l.search != nil {
		l.search.run(data, s.candidate)
	}
	if len(l.unfiltered) > 0 {
		s.allLines(l.unfiltered)
	}
	sort.Slice(s.hits, func(i, j int) bool {
		if s.hits[i].Group != s.hits[j].Group {
			return s.hits[i].Group < s.hits[j].Group
		}
		return s.hits[i].Line < s.hits[j].Line
	})
	return dedupe(s.hits)
}

// lineSearch holds the state of one Find call. Candidates arrive in text order,
// so each line is located once.
type lineSearch struct {
	lines *Lines
	data  []byte
	hits  []Hit

	start, end int // bounds of the current line; end is its newline or len(data)
	number     int
	found      []found // per pattern
	matched    []int   // group -> last line number it matched
}

// found records which literal sets of a pattern occur on a line.
type found struct {
	line int
	sets uint8
}

// candidate handles literals that end just before offset pos. A pattern runs
// when the last of its sets turns up.
func (s *lineSearch) candidate(pos int, sets []int) {
	if s.found == nil {
		s.found = make([]found, len(s.lines.patterns))
		s.matched = make([]int, s.lines.groups)
	}
	if pos-1 > s.end || s.end < 0 {
		s.moveTo(pos - 1)
	}
	for _, id := range sets {
		set := s.lines.sets[id]
		f, need := &s.found[set.pattern], s.lines.patterns[set.pattern].need
		if f.line != s.number {
			*f = found{line: s.number}
		}
		if f.sets == need {
			continue
		}
		if f.sets |= set.bit; f.sets == need {
			s.try(set.pattern)
		}
	}
}

func (s *lineSearch) moveTo(offset int) {
	from := s.end + 1
	start := from
	if i := bytes.LastIndexByte(s.data[from:offset], '\n'); i >= 0 {
		start = from + i + 1
	}
	s.number += 1 + bytes.Count(s.data[from:start], []byte{'\n'})
	s.start, s.end = start, len(s.data)
	if i := bytes.IndexByte(s.data[offset:], '\n'); i >= 0 {
		s.end = offset + i
	}
}

func (s *lineSearch) try(id int) {
	p := s.lines.patterns[id]
	if s.matched[p.group] == s.number {
		return
	}
	line := s.data[s.start:s.end]
	if p.re.Match(line) {
		s.matched[p.group] = s.number
		s.hits = append(s.hits, Hit{Group: p.group, Line: s.number, Text: line})
	}
}

func (s *lineSearch) allLines(patterns []int) {
	number := 0
	for line := range bytes.SplitSeq(s.data, []byte{'\n'}) {
		number++
		for _, id := range patterns {
			if p := s.lines.patterns[id]; p.re.Match(line) {
				s.hits = append(s.hits, Hit{Group: p.group, Line: number, Text: line})
			}
		}
	}
}

func dedupe(sorted []Hit) []Hit {
	out := sorted[:0]
	for _, h := range sorted {
		if n := len(out); n > 0 && out[n-1].Group == h.Group && out[n-1].Line == h.Line {
			continue
		}
		out = append(out, h)
	}
	return out
}
