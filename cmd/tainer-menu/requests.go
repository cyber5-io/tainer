package main

// openRequests carries a tray click to the running menu; clicks that
// arrive before the last was served fold into it. A click before the tray
// is ready waits here until onReady starts reading.
var openRequests = make(chan struct{}, 1)

func requestOpen() {
	select {
	case openRequests <- struct{}{}:
	default:
	}
}
