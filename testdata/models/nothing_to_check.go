// want: unsupported
package m

// Nothing here is exported, so there is no action to run and no rule to
// break: this must not pass.

var count int

func increment() { count++ }

func small() bool { return count < 3 }
