package match

import "sort"

// automaton is an Aho-Corasick matcher over ASCII-lowercased bytes: it finds
// every occurrence of many literals in one pass over the text, however many
// literals there are.
type automaton struct {
	// class maps a byte to its column. Bytes that occur in no literal share
	// column 0, which keeps the table small enough to stay in cache.
	class  [256]uint8
	stride int
	// next holds, per state and column, the following state. States are stored
	// as row offsets so a step needs no multiplication.
	next []int32
	// output holds the owners of the literals that end in a state.
	output [][]int
}

func newAutomaton(owners map[string][]int) *automaton {
	if len(owners) == 0 {
		return nil
	}
	literals := make([]string, 0, len(owners))
	for lit := range owners {
		literals = append(literals, lit)
	}
	sort.Strings(literals)

	a := &automaton{stride: 1}
	for _, lit := range literals {
		for i := range len(lit) {
			if a.class[lit[i]] == 0 {
				a.class[lit[i]] = uint8(a.stride)
				a.stride++
			}
		}
	}
	for c := 'A'; c <= 'Z'; c++ {
		a.class[c] = a.class[c+'a'-'A']
	}

	a.addState()
	for _, lit := range literals {
		state := 0
		for i := range len(lit) {
			slot := state*a.stride + int(a.class[lit[i]])
			if a.next[slot] == 0 {
				a.next[slot] = int32(a.addState())
			}
			state = int(a.next[slot])
		}
		a.output[state] = owners[lit]
	}
	a.link()
	for i := range a.next {
		a.next[i] *= int32(a.stride)
	}
	return a
}

func (a *automaton) addState() int {
	a.next = append(a.next, make([]int32, a.stride)...)
	a.output = append(a.output, nil)
	return len(a.output) - 1
}

// link turns the trie into a complete transition table: a missing edge goes
// where the longest proper suffix that is also a prefix would go.
func (a *automaton) link() {
	fail := make([]int32, len(a.output))
	var queue []int32
	for c := range a.stride {
		if child := a.next[c]; child != 0 {
			queue = append(queue, child)
		}
	}
	for len(queue) > 0 {
		state := queue[0]
		queue = queue[1:]
		row, failRow := int(state)*a.stride, int(fail[state])*a.stride
		if inherited := a.output[fail[state]]; len(inherited) > 0 {
			a.output[state] = union(a.output[state], inherited)
		}
		for c := range a.stride {
			if child := a.next[row+c]; child != 0 {
				fail[child] = a.next[failRow+c]
				queue = append(queue, child)
			} else {
				a.next[row+c] = a.next[failRow+c]
			}
		}
	}
}

// run calls found with the offset after each literal occurrence and the owners
// of the literals ending there, in text order.
func (a *automaton) run(data []byte, found func(end int, owners []int)) {
	state := int32(0)
	stride := int32(a.stride)
	for i, b := range data {
		state = a.next[state+int32(a.class[b])]
		if state != 0 {
			if owners := a.output[state/stride]; owners != nil {
				found(i+1, owners)
			}
		}
	}
}

func union(a, b []int) []int {
	seen := map[int]bool{}
	var out []int
	for _, set := range [][]int{a, b} {
		for _, v := range set {
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	return out
}
