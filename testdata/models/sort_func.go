// want: invariant NotAllSorted
// tlc: skip (function values are not translated to TLA+)
package m

import (
	"slices"
	"sort"
)

// The library sorts that take a function. Many items compare equal, so the
// order they end in, and how often the function is called, are those of
// Go's own sort; the replay checks both, for each of the four.

type Item struct{ K, Tag int }

var order [4][]int // the tags, in the order each sort left them
var calls [4]int

//tla:values how 0, 1, 2, 3
func Sort(how int) {
	if calls[how] > 0 {
		return
	}
	var items []Item
	for i := 0; i < 20; i++ {
		items = append(items, Item{K: (i * 7) % 3, Tag: i})
	}
	n := 0
	switch how {
	case 0:
		slices.SortFunc(items, func(a, b Item) int { n++; return a.K - b.K })
	case 1:
		slices.SortStableFunc(items, func(a, b Item) int { n++; return b.K - a.K })
	case 2:
		sort.Slice(items, func(i, j int) bool { n++; return items[i].K < items[j].K })
	case 3:
		sort.SliceStable(items, func(i, j int) bool { n++; return items[i].K > items[j].K })
	}
	calls[how] = n
	for _, it := range items {
		order[how] = append(order[how], it.Tag)
	}
	if slices.IndexFunc(items, func(it Item) bool { return it.Tag == 3 }) < 0 ||
		slices.ContainsFunc(items, func(it Item) bool { return it.Tag == 99 }) {
		calls[how] = -1
	}
}

func NotAllSorted() bool {
	return calls[0] == 0 || calls[1] == 0 || calls[2] == 0 || calls[3] == 0
}
