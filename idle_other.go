//go:build !windows

package main

import "time"

// idleTime can't be read here, so the user always counts as active; time
// asleep or with Clockwork closed still counts as away.
func idleTime() time.Duration { return 0 }
