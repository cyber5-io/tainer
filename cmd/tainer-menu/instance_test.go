package main

import (
	"errors"
	"testing"
	"time"
)

type fakeInstanceBus struct {
	owned    bool
	claimErr error
	askErr   error
	asked    int
}

func (f *fakeInstanceBus) claim() (bool, error) { return f.owned, f.claimErr }
func (f *fakeInstanceBus) askOwnerToOpen() error {
	f.asked++
	return f.askErr
}

func TestFirstInstance(t *testing.T) {
	cases := []struct {
		name      string
		bus       fakeInstanceBus
		wantRun   bool
		wantAsked int
	}{
		{"we own the name: run", fakeInstanceBus{owned: true}, true, 0},
		{"another copy owns it: hand off and leave", fakeInstanceBus{owned: false}, false, 1},
		{"no bus to ask: run anyway", fakeInstanceBus{claimErr: errors.New("no session bus")}, true, 0},
		{"the owner doesn't answer: still leave", fakeInstanceBus{askErr: errors.New("timeout")}, false, 1},
	}
	for _, c := range cases {
		b := c.bus
		if got := firstInstance(&b); got != c.wantRun || b.asked != c.wantAsked {
			t.Errorf("%s: run=%v asked=%d, want run=%v asked=%d", c.name, got, b.asked, c.wantRun, c.wantAsked)
		}
	}
}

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
