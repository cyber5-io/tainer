package main

import (
	"testing"
	"time"
)

func TestOpenRequestsNeverBlockAndCoalesce(t *testing.T) {
	for len(openRequests) > 0 {
		<-openRequests
	}
	done := make(chan struct{})
	go func() {
		requestOpen()
		requestOpen()
		requestOpen()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("requestOpen blocked with nobody reading")
	}
	if n := len(openRequests); n != 1 {
		t.Fatalf("pending opens = %d, want 1", n)
	}
	<-openRequests
}
