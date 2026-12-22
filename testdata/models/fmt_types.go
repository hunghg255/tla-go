// want: pass 1
// tlc: skip (package fmt is not translated to TLA+)
package m

// What fmt prints depends on an argument's type.

import (
	"errors"
	"fmt"
	"time"
)

type Color int

func (c Color) String() string { return [...]string{"red", "blue"}[c] }

type Item struct {
	C      Color
	hidden Color
	B      []byte
	P      *Item
}

var bad = ""

func is(got, want string) {
	if got != want && bad == "" {
		bad = got + " is not " + want
	}
}

func Run() {
	c := Color(1)
	is(fmt.Sprint(c, 2), "blue 2")
	is(fmt.Sprintf("%d %v %s %q|%6s", c, c, c, c, c), `1 blue blue "blue"|  blue`)
	is(fmt.Sprint(Item{C: 1, hidden: 1, B: []byte("hi")}), "{blue 1 [104 105] <nil>}")
	is(fmt.Sprintf("%+v", &Item{}), "&{C:red hidden:0 B:[] P:<nil>}")
	is(fmt.Sprintf("%x|%5d|%-4d|%s", "hi", 7, 8, []string{"a", "b"}), "6869|    7|8   |[a b]")
	is(fmt.Sprintf("%d %s", 1, 2), "1 %!s(int=2)")
	is(fmt.Sprint(map[Color]int{1: 1, 0: 2}), "map[red:2 blue:1]")
	is(fmt.Sprint(2*time.Second, float32(0.1), errors.New("no")), "2s 0.1 no")
	is(fmt.Sprintf("%v %d", errors.Is(fmt.Errorf("a %d: %w", 1, errNo), errNo), []int{1, 2}), "true [1 2]")
}

var errNo = errors.New("no")

func Right() bool { return bad == "" }
