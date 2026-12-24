// want: invariant NoneLost
// tlc: skip (interfaces are not translated to TLA+)
package m

// A service that takes its store as an interface: the call goes to the type
// the interface holds, here one that wraps another.

import "github.com/hunghg255/tla-go/tla"

type Store interface {
	Get(key string) (int, bool)
	Put(key string, n int)
}

type Mem struct{ data map[string]int }

func (m *Mem) Get(key string) (int, bool) { n, ok := m.data[key]; return n, ok }
func (m *Mem) Put(key string, n int)      { m.data[key] = n }

// Counting counts the writes; Get is the embedded store's.
type Counting struct {
	Store
	writes int
}

func (c *Counting) Put(key string, n int) {
	c.writes++
	c.Store.Put(key, n)
}

type Service struct{ store Store }

func (s *Service) Read() int {
	n, _ := s.store.Get("hits")
	return n
}

var svc = &Service{store: &Counting{Store: &Mem{data: map[string]int{}}}}

//tla:max_calls 2
func Hit() {
	n := svc.Read()
	tla.Yield()
	svc.store.Put("hits", n+1)
}

func NoneLost() bool {
	c, ok := svc.store.(*Counting)
	return ok && c.writes == svc.Read()
}
