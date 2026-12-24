// want: invariant Few
package m

type At struct{ X, Y int }

var seen = map[At]bool{}

func See() {
	seen[At{9, 1}] = true
	seen[At{10, 1}] = true
}

func Few() bool { return len(seen) < 2 }
