// want: pass 6
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

import "sync"

type Group struct {
	sync.Mutex
	*sync.WaitGroup
	done int
}

var returned = false
var g = Group{WaitGroup: &sync.WaitGroup{}}

//tla:max_calls 1
func Run() {
	g.Add(2)
	for range 2 {
		go func() {
			defer g.Done()
			g.Lock()
			g.done++
			g.Unlock()
		}()
	}
	g.Wait()
	returned = true
}

func AllDone() bool { return !returned || g.done == 2 }
