// want: invariant NotStuck
package m

type Light string

const (
	Red    Light = "red"
	Green  Light = "green"
	Yellow Light = "yellow"
	Broken Light = "broken"
)

var light = Red

func Tick() {
	switch light {
	case Red:
		light = Green
	case Green:
		light = Yellow
	case Yellow:
		light = Broken // bug: should be Red
	}
}

func NotStuck() bool {
	return light != Broken
}
