package check

import (
	"fmt"
	"go/ast"
	"sort"

	"github.com/hunghg255/tla-go/internal/model"
)

// Liveness: for each property, look for a fair behaviour that breaks it.
//
// A counterexample is a path from an initial state into a set of states it
// may stay in forever, followed by either stuttering in one state or a loop
// through a strongly connected component. Fairness decides which of those
// are legal behaviours:
//
//   - stuttering forever in s is fair when no fair action is enabled in s;
//   - a loop through component C honours a weakly fair action when C takes
//     it on one of its edges or some state of C disables it;
//   - it honours a strongly fair action when C takes it, or no state of C
//     enables it. If neither, the states enabling it are dropped and the
//     rest is split again (Emerson and Lei's fair-cycle algorithm).

type predicate func(i int32) (bool, *Result)

func (c *Checker) predicate(decl *ast.FuncDecl, name string) predicate {
	cache := map[int32]bool{}
	return func(i int32) (bool, *Result) {
		if v, ok := cache[i]; ok {
			return v, nil
		}
		v, err := c.in.CallRule(decl, c.states[i], nil)
		if res := c.ruleError(err, name, i, ""); res != nil {
			return false, res
		}
		b, _ := v.(bool)
		cache[i] = b
		return b, nil
	}
}

func (c *Checker) fairness() map[int32]model.Fairness {
	out := map[int32]model.Fairness{}
	for i, a := range c.m.Actions {
		if a.Fairness != model.Unfair {
			out[int32(i)] = a.Fairness
		}
	}
	if c.opts.FairClock {
		out[-1] = model.WeakFair // the "time passes" steps
	}
	return out
}

// enabledKeys lists the fair keys enabled in a state.
func (c *Checker) enabledKeys(i int32, fair map[int32]model.Fairness) map[string]model.Fairness {
	out := map[string]model.Fairness{}
	for _, e := range c.edges[i] {
		if f, ok := fair[e.action]; ok {
			out[e.key] = f
		}
	}
	return out
}

func (c *Checker) checkProperties() *Result {
	if len(c.m.Properties) == 0 {
		return nil
	}
	fair := c.fairness()
	for _, p := range c.m.Properties {
		if res := c.checkProperty(p, fair); res != nil {
			return res
		}
	}
	return nil
}

func (c *Checker) checkProperty(p *model.Property, fair map[int32]model.Fairness) *Result {
	P := c.predicate(p.Decl, p.Name)
	n := int32(len(c.states))
	allowed := make([]bool, n)
	needBad := false // eventually_always: the loop must visit a state where P is false
	var bad []bool
	var starts []int32
	viaAny := false // the prefix may go anywhere before the start states
	switch p.Kind {
	case model.Eventually:
		for i := int32(0); i < n; i++ {
			v, res := P(i)
			if res != nil {
				return res
			}
			allowed[i] = !v
			if c.parent[i] < 0 && !v {
				starts = append(starts, i)
			}
		}
	case model.AlwaysEventually:
		viaAny = true
		for i := int32(0); i < n; i++ {
			v, res := P(i)
			if res != nil {
				return res
			}
			allowed[i] = !v
			if !v {
				starts = append(starts, i)
			}
		}
	case model.EventuallyAlways:
		viaAny = true
		needBad = true
		bad = make([]bool, n)
		for i := int32(0); i < n; i++ {
			v, res := P(i)
			if res != nil {
				return res
			}
			allowed[i] = true
			bad[i] = !v
			starts = append(starts, i)
		}
	case model.LeadsTo:
		viaAny = true
		Q := c.predicate(p.Other, p.Other.Name.Name)
		for i := int32(0); i < n; i++ {
			q, res := Q(i)
			if res != nil {
				return res
			}
			allowed[i] = !q
			if !q {
				v, res := P(i)
				if res != nil {
					return res
				}
				if v {
					starts = append(starts, i)
				}
			}
		}
	}
	// States reachable from the start states, staying in allowed states.
	dist := make([]int32, n)
	from := make([]int32, n)
	for i := range dist {
		dist[i] = -1
		from[i] = -1
	}
	var queue []int32
	for _, s := range starts {
		if dist[s] < 0 {
			dist[s] = 0
			queue = append(queue, s)
		}
	}
	for h := 0; h < len(queue); h++ {
		u := queue[h]
		for _, e := range c.edges[u] {
			if allowed[e.to] && dist[e.to] < 0 {
				dist[e.to] = dist[u] + 1
				from[e.to] = u
				queue = append(queue, e.to)
			}
		}
	}
	inSet := make([]bool, n)
	for _, u := range queue {
		inSet[u] = true
	}
	// Candidates, in BFS order: first stuttering states, then components.
	cost := func(i int32) int32 {
		if viaAny {
			// prefix through any states to the start, then within the set
			root := i
			for from[root] >= 0 {
				root = from[root]
			}
			return c.depth[root] + dist[i]
		}
		return dist[i]
	}
	c.rank = cost
	bestCost := int32(-1)
	var best *lasso
	consider := func(l *lasso) {
		if k := cost(l.entry); best == nil || k < bestCost {
			best, bestCost = l, k
		}
	}
	for _, u := range queue {
		if needBad && !bad[u] {
			continue
		}
		if len(c.enabledKeys(u, fair)) == 0 {
			consider(&lasso{entry: u, stutter: true})
		}
	}
	for _, comp := range c.sccs(inSet) {
		if l := c.fairComponent(comp, fair, bad, needBad); l != nil {
			consider(l)
		}
	}
	if best == nil {
		return nil
	}
	// The prefix: to the start state, then within the set to the entry.
	var path []int32
	for u := best.entry; u >= 0; u = from[u] {
		path = append(path, u)
	}
	for l, r := 0, len(path)-1; l < r; l, r = l+1, r-1 {
		path[l], path[r] = path[r], path[l]
	}
	trace := c.trace(path[0])
	for k := 1; k < len(path); k++ {
		trace = append(trace, TraceStep{Label: c.edgeLabel(path[k-1], path[k]), State: c.states[path[k]]})
	}
	res := c.result(PropertyViolated, p.Name, fmt.Sprintf("Temporal property %s was violated.", p.Name), trace)
	if best.stutter {
		res.Stutter = true
		return res
	}
	loopStart := len(trace)
	for k, step := range best.tour {
		if k == len(best.tour)-1 {
			res.LoopTo = loopStart
			res.LoopLabel = step.label
			break
		}
		trace = append(trace, TraceStep{Label: step.label, State: c.states[step.to]})
	}
	res.Trace = trace
	return res
}

func (c *Checker) edgeLabel(u, v int32) string {
	for _, e := range c.edges[u] {
		if e.to == v {
			return e.label
		}
	}
	return "?"
}

type lasso struct {
	entry   int32
	stutter bool
	tour    []edge // a loop from entry back to entry
}

// sccs splits the states marked in set into strongly connected components
// (Tarjan's algorithm, iterative), keeping only components with an edge.
func (c *Checker) sccs(set []bool) [][]int32 {
	n := int32(len(set))
	index := make([]int32, n)
	low := make([]int32, n)
	onStack := make([]bool, n)
	for i := range index {
		index[i] = -1
	}
	var stack []int32
	var out [][]int32
	next := int32(0)
	type frame struct {
		v int32
		e int
	}
	for root := int32(0); root < n; root++ {
		if !set[root] || index[root] >= 0 {
			continue
		}
		call := []frame{{root, 0}}
		index[root], low[root] = next, next
		next++
		stack = append(stack, root)
		onStack[root] = true
		for len(call) > 0 {
			f := &call[len(call)-1]
			v := f.v
			if f.e < len(c.edges[v]) {
				w := c.edges[v][f.e].to
				f.e++
				if !set[w] {
					continue
				}
				if index[w] < 0 {
					index[w], low[w] = next, next
					next++
					stack = append(stack, w)
					onStack[w] = true
					call = append(call, frame{w, 0})
				} else if onStack[w] && index[w] < low[v] {
					low[v] = index[w]
				}
				continue
			}
			call = call[:len(call)-1]
			if len(call) > 0 {
				p := call[len(call)-1].v
				if low[v] < low[p] {
					low[p] = low[v]
				}
			}
			if low[v] == index[v] {
				var comp []int32
				for {
					w := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					onStack[w] = false
					comp = append(comp, w)
					if w == v {
						break
					}
				}
				if len(comp) > 1 {
					out = append(out, comp)
				}
			}
		}
	}
	return out
}

// fairComponent finds a fair loop inside a component, or returns nil.
func (c *Checker) fairComponent(comp []int32, fair map[int32]model.Fairness, bad []bool, needBad bool) *lasso {
	if c.rank != nil {
		sort.Slice(comp, func(a, b int) bool { return c.rank(comp[a]) < c.rank(comp[b]) })
	}
	in := map[int32]bool{}
	for _, v := range comp {
		in[v] = true
	}
	if needBad {
		hasBad := false
		for _, v := range comp {
			if bad[v] {
				hasBad = true
			}
		}
		if !hasBad {
			return nil
		}
	}
	type takenEdge struct {
		e    edge
		from int32
	}
	taken := map[string]takenEdge{}
	for _, v := range comp {
		for _, e := range c.edges[v] {
			if _, ok := taken[e.key]; !ok && in[e.to] {
				taken[e.key] = takenEdge{e, v}
			}
		}
	}
	// Fair keys: which are enabled where.
	enabledSomewhere := map[string]model.Fairness{}
	enabledEverywhere := map[string]bool{}
	first := true
	for _, v := range comp {
		keys := c.enabledKeys(v, fair)
		for k, f := range keys {
			enabledSomewhere[k] = f
		}
		if first {
			for k := range keys {
				enabledEverywhere[k] = true
			}
			first = false
		} else {
			for k := range enabledEverywhere {
				if _, ok := keys[k]; !ok {
					delete(enabledEverywhere, k)
				}
			}
		}
	}
	keys := make([]string, 0, len(enabledSomewhere))
	for k := range enabledSomewhere {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		f := enabledSomewhere[k]
		if _, ok := taken[k]; ok {
			continue
		}
		if f == model.WeakFair && enabledEverywhere[k] {
			return nil // a weakly fair action is always enabled and never taken
		}
		if f == model.StrongFair {
			// Drop the states that enable it and split the rest again.
			sub := make([]bool, len(c.states))
			for _, v := range comp {
				if _, ok := c.enabledKeys(v, fair)[k]; !ok {
					sub[v] = true
				}
			}
			for _, part := range c.sccs(sub) {
				if l := c.fairComponent(part, fair, bad, needBad); l != nil {
					return l
				}
			}
			return nil
		}
	}
	// Build the loop: visit one edge of each fair key taken, and a bad state.
	entry := comp[0]
	var tour []edge
	cur := entry
	walk := func(to int32) {
		tour = append(tour, c.pathWithin(in, cur, to)...)
		cur = to
	}
	for _, k := range keys {
		t, ok := taken[k]
		if !ok {
			continue
		}
		walk(t.from)
		tour = append(tour, t.e)
		cur = t.e.to
	}
	if needBad && !bad[cur] {
		for _, v := range comp {
			if bad[v] {
				walk(v)
				break
			}
		}
	}
	if len(tour) == 0 || cur != entry {
		if cur == entry {
			for _, e := range c.edges[entry] {
				if in[e.to] {
					tour = append(tour, e)
					cur = e.to
					break
				}
			}
		}
		walk(entry)
	}
	return &lasso{entry: entry, tour: tour}
}

// pathWithin finds the shortest path of edges from u to v inside a component.
func (c *Checker) pathWithin(in map[int32]bool, u, v int32) []edge {
	if u == v {
		return nil
	}
	prev := map[int32]edge{}
	prevNode := map[int32]int32{u: -1}
	queue := []int32{u}
	for h := 0; h < len(queue); h++ {
		x := queue[h]
		for _, e := range c.edges[x] {
			if !in[e.to] {
				continue
			}
			if _, ok := prevNode[e.to]; ok {
				continue
			}
			prevNode[e.to] = x
			prev[e.to] = e
			if e.to == v {
				var path []edge
				for y := v; y != u; y = prevNode[y] {
					path = append(path, prev[y])
				}
				for l, r := 0, len(path)-1; l < r; l, r = l+1, r-1 {
					path[l], path[r] = path[r], path[l]
				}
				return path
			}
			queue = append(queue, e.to)
		}
	}
	return nil
}
