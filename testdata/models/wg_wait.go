// want: pass 18
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// The fix of chan_pool_bug with a sync.WaitGroup: Run waits for both
// workers before it returns.

import "sync"

var mu sync.Mutex
var results []int
var returned = false

func worker(jobs <-chan int, wg *sync.WaitGroup) {
	defer wg.Done()
	for j := range jobs {
		mu.Lock()
		results = append(results, j)
		mu.Unlock()
	}
}

//tla:max_calls 1
func Run() {
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go worker(jobs, &wg)
	}
	jobs <- 1
	jobs <- 2
	close(jobs)
	wg.Wait()
	returned = true
}

func AllDone() bool { return !returned || len(results) == 2 }
