//go:build e2e

package main

// Links the MyGo automation plugin into development builds so the running
// app can be inspected with `mygo-automation` when MYGO_AUTOMATION is set.
import _ "github.com/egoist/mygo/plugins/automation"
