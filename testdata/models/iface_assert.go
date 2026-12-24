// want: runtime
// tlc: skip (interfaces are not translated to TLA+)
package m

// x.(T) without ok panics when x holds another type.

var cache = map[string]any{"limit": 3}

var limit int

func Load() { limit = cache["limit"].(int) }

func Break() {
	if limit == 3 {
		cache["limit"] = "3"
	}
}

func Small() bool { return limit <= 3 }
