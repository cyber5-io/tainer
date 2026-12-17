package main

import "testing"

func TestLaunchGateOwnActivateShowsNothing(t *testing.T) {
	var g launchGate
	if g.activate() {
		t.Fatal("the launch's own activate must not open the window")
	}
	if g.markReady() {
		t.Fatal("nothing was asked for, so ready presents nothing")
	}
	if !g.activate() {
		t.Fatal("a second launch after ready presents at once")
	}
}

func TestLaunchGateHoldsAnEagerSecondLaunch(t *testing.T) {
	var g launchGate
	g.activate()
	if g.activate() {
		t.Fatal("before ready there is no app to show")
	}
	g.activate() // a third launch folds into the held one
	if !g.markReady() {
		t.Fatal("the held activate must present once ready")
	}
	if g.markReady() {
		t.Fatal("a held activate is served once")
	}
}
