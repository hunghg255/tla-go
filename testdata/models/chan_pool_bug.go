// want: invariant AllDone
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// Run hands the jobs to two workers and returns without waiting for them,
// so its caller can see a partial result.

import "sync"

var mu sync.Mutex
var results []int
var returned = false

func worker(jobs <-chan int) {
	for j := range jobs {
		mu.Lock()
		results = append(results, j)
		mu.Unlock()
	}
}

//tla:max_calls 1
func Run() {
	jobs := make(chan int)
	go worker(jobs)
	go worker(jobs)
	jobs <- 1
	jobs <- 2
	close(jobs)
	returned = true
}

func AllDone() bool { return !returned || len(results) == 2 }
