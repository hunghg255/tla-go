// want: temporal
package m

type Light string

const (
	Red   Light = "red"
	Green Light = "green"
)

var light = Red

//tla:fair
func Toggle() {
	if light == Red {
		light = Green
	} else {
		light = Red
	}
}

//tla:always_eventually
func TurnsGreen() bool { return light == Green }

//tla:eventually_always
func StaysGreen() bool { return light == Green }
