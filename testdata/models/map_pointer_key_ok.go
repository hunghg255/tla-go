// want: pass 6
// tlc: skip (pointers are not translated to TLA+)
package m

// A key is found again after the state is copied: adding to it changes the
// entry instead of making another one, and delete removes it.

type Client struct{ Name string }

var (
	ann, bob = &Client{"ann"}, &Client{"bob"}
	hub      = map[*Client]int{ann: 0, bob: 0}
	sent     int
)

func Send() {
	if sent < 2 {
		sent++
		for c := range hub {
			hub[c]++
		}
	}
}

func Leave() { delete(hub, bob) }

func Counted() bool {
	n, ok := hub[bob]
	return hub[ann] == sent && (!ok || n == sent) && len(hub) <= 2
}
