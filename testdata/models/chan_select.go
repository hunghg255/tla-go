// want: invariant FirstIsA
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// When several cases of a select are ready, Go picks one at random, so the
// check tries each.

var a = make(chan string, 1)
var b = make(chan string, 1)
var got []string

func init() {
	a <- "a"
	b <- "b"
}

//tla:max_calls 1
func Take() {
	select {
	case v := <-a:
		got = append(got, v)
	case v := <-b:
		got = append(got, v)
	}
}

func FirstIsA() bool { return len(got) == 0 || got[0] == "a" }
