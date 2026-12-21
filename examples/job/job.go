// A job must eventually finish. Without fairness nothing says Finish is
// ever called; mark both actions //tla:fair and the check passes.
package job

type Status string

const (
	Queued  Status = "queued"
	Running Status = "running"
	Done    Status = "done"
)

var status = Queued

func Start() {
	if status != Queued {
		return
	}
	status = Running
}

func Finish() {
	if status != Running {
		return
	}
	status = Done
}

//tla:eventually
func Finishes() bool {
	return status == Done
}
