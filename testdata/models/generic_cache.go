// want: invariant SizeIsRight
// tlc: skip (pointers and function values)
package m

// Cache is a generic cache with a bug: Put counts a key it already has.
type Cache[K comparable, V any] struct {
	items   map[K]V
	size    int
	onEvict func(K, V)
}

func NewCache[K comparable, V any](onEvict func(K, V)) *Cache[K, V] {
	return &Cache[K, V]{items: map[K]V{}, onEvict: onEvict}
}

func (c *Cache[K, V]) Put(k K, v V) {
	c.items[k] = v
	c.size++
}

func (c *Cache[K, V]) Evict(k K) {
	if v, ok := c.items[k]; ok {
		delete(c.items, k)
		c.size--
		c.onEvict(k, v)
	}
}

type User struct{ Name string }

var evicted map[string]bool
var cache = NewCache(func(k string, u User) { evicted = map[string]bool{k + u.Name: true} })

func Put() {
	if cache.size < 3 {
		cache.Put("a", User{"ann"})
	}
}

func Evict() { cache.Evict("a") }

func SizeIsRight() bool { return cache.size == len(cache.items) }
