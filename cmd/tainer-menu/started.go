package main

import "github.com/cyber5-io/tainer/pkg/tainer/menulaunch"

// markStarted records that the menu has run for this user, so the tainer
// CLI never starts it on its own again (pkg/tainer/menulaunch): from now
// on signing in starts it, and quitting it is respected.
func markStarted() { _ = menulaunch.WriteStamp(menulaunch.UserStampPath()) }
