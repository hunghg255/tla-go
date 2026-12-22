// want: invariant AllDone
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// wg.Add inside the goroutine: Wait can run before any Add and return at
// once. go vet does not catch this; the check does.

import "sync"

var results []int
var returned = false

//tla:max_calls 1
func Run() {
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i := 1; i <= 2; i++ {
		go func() {
			wg.Add(1)
			defer wg.Done()
			mu.Lock()
			results = append(results, i)
			mu.Unlock()
		}()
	}
	wg.Wait()
	returned = true
}

func AllDone() bool { return !returned || len(results) == 2 }
