// want: pass 7
package m

type Who string

const (
	Alice  Who = "alice"
	Bob    Who = "bob"
	Nobody Who = ""
)

//tla:any
var holder Who

var turns = 0

func Pass() {
	if turns >= 2 {
		return
	}
	turns++
	if holder == Alice {
		holder = Bob
	} else {
		holder = Alice
	}
}

func Ordered() bool {
	return holder != Nobody || turns == 0
}
