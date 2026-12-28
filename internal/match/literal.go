package match

import (
	"cmp"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// maxLiterals bounds how many alternatives one pattern may expand to.
	maxLiterals = 64
	// minLiteralLen is the shortest literal worth searching for. Anything
	// shorter occurs on so many lines that the search would not narrow them.
	minLiteralLen = 3
	maxClassSize  = 8

	// maxSets is how many sets one pattern may search for, and minExtraLen the
	// shortest literal in any set but the first. A short extra literal costs
	// more to look for than it saves.
	maxSets     = 2
	minExtraLen = 5
)

// requiredLiterals returns sets of ASCII-lowercased strings. Every text the
// pattern matches holds at least one string of each set. No sets means that
// there is nothing useful to search for. Callers must fold the searched text
// the same way, and must treat text holding one of foldOutliers as a possible
// match.
func requiredLiterals(pattern string) ([][]string, error) {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil, err
	}
	sets := analyze(re.Simplify()).sets()
	slices.SortStableFunc(sets, compareSets)
	n := 0
	for n < min(len(sets), maxSets) && shortest(sets[n]) >= minLiteralLen &&
		(n == 0 || shortest(sets[n]) >= minExtraLen) {
		n++
	}
	return sets[:n], nil
}

// foldOutliers are the non-ASCII characters that (?i) treats as equal to an
// ASCII letter: the Kelvin sign for "k" and the long s for "s". Lowercasing
// ASCII bytes does not fold them.
var foldOutliers = []string{"\u212a", "\u017f"}

// literalInfo describes what an expression can match. exact, when not nil, is
// every string it matches. Of each set in required, one string must occur.
type literalInfo struct {
	exact    []string
	required [][]string
}

func (i literalInfo) sets() [][]string {
	if i.exact != nil {
		return append(slices.Clip(i.required), i.exact)
	}
	return i.required
}

// best returns the most selective set, or nil.
func (i literalInfo) best() []string {
	sets := i.sets()
	if len(sets) == 0 {
		return nil
	}
	return slices.MinFunc(sets, compareSets)
}

func analyze(re *syntax.Regexp) literalInfo {
	switch re.Op {
	case syntax.OpEmptyMatch, syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText,
		syntax.OpEndText, syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return literalInfo{exact: []string{""}}
	case syntax.OpLiteral:
		return analyzeLiteral(re)
	case syntax.OpCharClass:
		return analyzeClass(re)
	case syntax.OpCapture:
		return analyze(re.Sub[0])
	case syntax.OpQuest:
		if sub := analyze(re.Sub[0]); sub.exact != nil && len(sub.exact) < maxLiterals {
			return literalInfo{exact: append([]string{""}, sub.exact...)}
		}
	case syntax.OpPlus:
		return literalInfo{required: analyze(re.Sub[0]).sets()}
	case syntax.OpAlternate:
		return analyzeAlternate(re)
	case syntax.OpConcat:
		return analyzeConcat(re)
	}
	return literalInfo{}
}

func analyzeLiteral(re *syntax.Regexp) literalInfo {
	for _, r := range re.Rune {
		if r == utf8.RuneError {
			return literalInfo{} // also matches invalid bytes
		}
		if re.Flags&syntax.FoldCase != 0 && r >= utf8.RuneSelf && unicode.SimpleFold(r) != r {
			return literalInfo{}
		}
	}
	return literalInfo{exact: []string{lowerASCII(string(re.Rune))}}
}

func analyzeClass(re *syntax.Regexp) literalInfo {
	seen := map[string]bool{}
	var out []string
	for i := 0; i+1 < len(re.Rune); i += 2 {
		if re.Rune[i+1]-re.Rune[i] >= maxClassSize*2 {
			return literalInfo{}
		}
		for r := re.Rune[i]; r <= re.Rune[i+1]; r++ {
			s := lowerASCII(string(r))
			if r == utf8.RuneError {
				return literalInfo{}
			}
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	if len(out) == 0 || len(out) > maxClassSize {
		return literalInfo{}
	}
	return literalInfo{exact: out}
}

func analyzeAlternate(re *syntax.Regexp) literalInfo {
	var exact, required []string
	allExact, allRequired := true, true
	for _, sub := range re.Sub {
		info := analyze(sub)
		if info.exact == nil {
			allExact = false
		}
		exact = append(exact, info.exact...)
		best := info.best()
		if best == nil {
			allRequired = false
		}
		required = append(required, best...)
	}
	switch {
	case allExact && len(exact) <= maxLiterals:
		return literalInfo{exact: exact}
	case allRequired && len(required) <= maxLiterals:
		return literalInfo{required: [][]string{required}}
	}
	return literalInfo{}
}

func analyzeConcat(re *syntax.Regexp) literalInfo {
	run := []string{""} // every string the current unbroken stretch matches
	var required [][]string
	whole := true
	for _, sub := range re.Sub {
		info := analyze(sub)
		if info.exact != nil && len(run)*len(info.exact) <= maxLiterals {
			run = cross(run, info.exact)
			continue
		}
		whole = false
		required = append(append(required, run), info.required...)
		if info.exact != nil {
			run = info.exact
		} else {
			run = []string{""}
		}
	}
	if whole {
		return literalInfo{exact: run}
	}
	return literalInfo{required: append(required, run)}
}

func cross(prefixes, suffixes []string) []string {
	out := make([]string, 0, len(prefixes)*len(suffixes))
	for _, p := range prefixes {
		for _, s := range suffixes {
			out = append(out, p+s)
		}
	}
	return out
}

// compareSets puts the more selective set first: the longer shortest member,
// then the smaller set.
func compareSets(a, b []string) int {
	return cmp.Or(cmp.Compare(shortest(b), shortest(a)), cmp.Compare(len(a), len(b)))
}

func shortest(set []string) int {
	n := len(set[0])
	for _, s := range set[1:] {
		n = min(n, len(s))
	}
	return n
}

func lowerASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}
