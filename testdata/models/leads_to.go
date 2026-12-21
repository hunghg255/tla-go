// want: pass 3
package m

type Status string

const (
	Queued  Status = "queued"
	Running Status = "running"
	Done    Status = "done"
)

var status = Queued

//tla:fair
func Start() {
	if status == Queued {
		status = Running
	}
}

//tla:fair
func Finish() {
	if status == Running {
		status = Done
	}
}

func isDone() bool { return status == Done }

//tla:leads_to isDone
func IsRunning() bool { return status == Running }
