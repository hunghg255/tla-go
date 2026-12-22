// want: pass 28
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// The fix of chan_pool_bug: each worker reports on done when it is
// finished, and Run waits for both.

import "sync"

var mu sync.Mutex
var results []int
var returned = false

func worker(jobs <-chan int, done chan<- bool) {
	for j := range jobs {
		mu.Lock()
		results = append(results, j)
		mu.Unlock()
	}
	done <- true
}

//tla:max_calls 1
func Run() {
	jobs := make(chan int)
	done := make(chan bool)
	go worker(jobs, done)
	go worker(jobs, done)
	jobs <- 1
	jobs <- 2
	close(jobs)
	<-done
	<-done
	returned = true
}

func AllDone() bool { return !returned || len(results) == 2 }
