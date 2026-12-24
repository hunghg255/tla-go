// want: pass 2
// tlc: skip (interfaces and pointers)
package m

import (
	"cmp"
	"errors"
	"fmt"
	"sort"
)

// Two instances of a generic type are two types, and so are the types that
// two instances of a generic function declare.

type Pair[K comparable, V any] struct {
	Key K
	Val V
}

type Repo[T any] interface {
	Find(id int) (T, error)
	Save(T) int
}

type memory[T any] struct{ rows []T }

var errMissing = errors.New("missing")

func (m *memory[T]) Find(id int) (row T, err error) {
	if id >= len(m.rows) {
		return row, fmt.Errorf("%w: %d", errMissing, id)
	}
	return m.rows[id], nil
}

func (m *memory[T]) Save(row T) int {
	m.rows = append(m.rows, row)
	return len(m.rows) - 1
}

type Tree[K cmp.Ordered, V any] struct {
	key         K
	val         V
	left, right *Tree[K, V]
}

func (t *Tree[K, V]) Put(k K, v V) *Tree[K, V] {
	if t == nil {
		return &Tree[K, V]{key: k, val: v}
	}
	switch c := cmp.Compare(k, t.key); {
	case c < 0:
		t.left = t.left.Put(k, v)
	case c > 0:
		t.right = t.right.Put(k, v)
	default:
		t.val = v
	}
	return t
}

func (t *Tree[K, V]) Walk(f func(K, V)) {
	if t != nil {
		t.left.Walk(f)
		f(t.key, t.val)
		t.right.Walk(f)
	}
}

func mapTo[T, U any](xs []T, f func(T) U) []U {
	var out []U
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}

func keys[M ~map[K]V, K cmp.Ordered, V any](m M) []K {
	var out []K
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func boxed[T any](x T) any {
	type box struct{ x T }
	return box{x}
}

func is[T any](x any) bool {
	_, ok := x.(T)
	return ok
}

type setter[T any] interface {
	*T
	Set(string)
}

type config struct{ name string }

func (c *config) Set(s string) { c.name = s }

func parse[T any, P setter[T]](s string) T {
	var t T
	P(&t).Set(s)
	return t
}

func half[T ~int8 | ~float64](x T) T { return (x + x) / 4 }

var users Repo[Pair[int, string]] = &memory[Pair[int, string]]{}
var tree *Tree[string, int]
var bad string

func check(what string, ok bool) {
	if !ok {
		bad = what
	}
}

func Run() {
	if tree != nil {
		return
	}
	id := users.Save(Pair[int, string]{7, "ann"})
	u, err := users.Find(id)
	check("find", u.Val == "ann" && err == nil)
	_, err = users.Find(5)
	check("find nothing", errors.Is(err, errMissing))

	for i, k := range []string{"m", "a", "z", "a"} {
		tree = tree.Put(k, i)
	}
	order := ""
	tree.Walk(func(k string, v int) { order += fmt.Sprint(k, v) })
	check("walk", order == "a3m0z2")

	check("mapTo", fmt.Sprint(mapTo([]int{1, 2}, func(i int) string { return fmt.Sprint(i * 2) })) == "[2 4]")
	check("keys", fmt.Sprint(keys(map[int8]bool{3: true, 1: true})) == "[1 3]")
	check("one local type", boxed(1) == boxed(1))
	check("two local types", boxed[any](1) != boxed(1))
	check("two instances", !is[Pair[int, int]](any(Pair[int, int8]{1, 1})))
	check("an interface argument", is[Repo[Pair[int, string]]](users) && !is[Repo[int]](users))
	check("pointer constraint", parse[config]("x").name == "x")
	check("int8 wraps", half(int8(100)) == -14 && half(3.0) == 1.5)
}

func AllRight() bool { return bad == "" }
