// want: pass 4
package m

var stock = map[string]int{"apple": 1, "pear": 1}
var sold = 0

func available(item string) bool {
	return stock[item] > 0
}

func take(item string) {
	stock[item]--
	sold++
}

type Fruit string

const (
	Apple Fruit = "apple"
	Pear  Fruit = "pear"
)

func Sell(f Fruit) {
	if !available(string(f)) {
		return
	}
	take(string(f))
}

func NeverNegative() bool {
	for _, n := range stock {
		if n < 0 {
			return false
		}
	}
	return true
}

func SoldMatches() bool {
	return sold+stock["apple"]+stock["pear"] == 2
}
