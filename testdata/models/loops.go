// want: pass 10
package m

var counts = [3]int{}

func total() int {
	sum := 0
	for i := 0; i < len(counts); i++ {
		sum += counts[i]
	}
	return sum
}

//tla:values i 0, 1, 2
func Add(i int) {
	if total() >= 2 {
		return
	}
	counts[i]++
}

func Bounded() bool {
	return total() <= 2
}
