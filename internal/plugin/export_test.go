package plugin

import "time"

// SetCallTimeout shortens the hook timeout and returns the undo function.
func SetCallTimeout(d time.Duration) func() {
	old := callTimeout
	callTimeout = d
	return func() { callTimeout = old }
}
