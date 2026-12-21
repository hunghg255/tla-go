// A server flaps up and down; weak fairness on Send is not enough to
// deliver, because flapping keeps switching Send off. Make Send
// //tla:strong_fair and the check passes.
package flap

type Server string

const (
	Up   Server = "up"
	Down Server = "down"
)

var server = Up
var isSent = false

//tla:fair
func Flap() {
	if server == Up {
		server = Down
	} else {
		server = Up
	}
}

//tla:fair
func Send() {
	if server == Down || isSent {
		return
	}
	isSent = true
}

//tla:eventually
func Delivers() bool {
	return isSent
}
