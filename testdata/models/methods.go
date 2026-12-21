// want: invariant Fresh
package m

type Cache struct {
	Value int
	Valid bool
}

func (c *Cache) Set(v int) {
	c.Value = v
	c.Valid = true
}

func (c Cache) Get() (int, bool) {
	return c.Value, c.Valid
}

var cache Cache
var source = 0

func Write() {
	if source >= 2 {
		return
	}
	source++ // bug: forgets to refresh the cache
}

func Read() {
	cache.Set(source)
}

func Fresh() bool {
	v, ok := cache.Get()
	return !ok || v == source
}
