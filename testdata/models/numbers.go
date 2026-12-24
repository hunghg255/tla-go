// want: pass 1
// tlc: skip (unsigned 64-bit and floating-point numbers are not translated to TLA+)
package m

import "slices"

// Unsigned 64-bit numbers above the largest int64, and float32.

var big uint64 = 1<<64 - 1
var bad = ""

func is(ok bool, what string) {
	if !ok && bad == "" {
		bad = what
	}
}

func Run() {
	is(big > 1 && big/3 == 6148914691236517205 && big%10 == 5, "order and division")
	is(big+1 == 0 && ^uint64(0) == big && big>>63 == 1, "wrapping")
	is(max(big, 1) == big && float64(big) == 18446744073709551616, "max and conversion")
	is(1<<big == 0, "a huge shift")
	m := map[uint64]int{big: 1}
	v, ok := m[big]
	_, no := m[1]
	is(v == 1 && ok && !no, "a map key")

	third := float32(1) / 3
	is(float64(third) != 1.0/3, "float32 keeps 24 bits")
	is(third*3 == 1, "and rounds each result")

	var none []int
	is(append([]int(nil), none...) == nil, "appending nothing to nil")
	zero := 0.0
	keys := map[float64]int{-zero: 1}
	keys[0]++
	is(len(keys) == 1, "-0 and 0 are one key")

	minus := -zero // -0: only the sign of a constant 0 is lost
	is(1/max(minus, zero) > 0 && 1/max(zero, minus) > 0, "the largest of -0 and 0")
	is(1/min(minus, zero) < 0 && 1/slices.Min([]float64{zero, minus}) < 0, "the smallest")
	nan := zero / zero
	top := slices.Max([]float64{1, nan})
	is(max(1, nan) != max(1, nan) && min(nan, 1) != min(nan, 1) && top != top, "NaN wins")
	fs := []float64{2, nan, 1}
	slices.Sort(fs)
	is(fs[0] != fs[0] && fs[1] == 1 && fs[2] == 2, "and sorts first")
}

func Right() bool { return bad == "" }
