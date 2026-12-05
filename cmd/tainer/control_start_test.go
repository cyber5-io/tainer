package main

import "testing"

func TestParseControlEnsureArgs(t *testing.T) {
	cases := []struct {
		args      []string
		start, ok bool
	}{
		{[]string{"ensure"}, false, true},
		{[]string{"ensure", "--start"}, true, true},
		{[]string{"ensure", "--bogus"}, false, false},
		{[]string{"update"}, false, false},
		{nil, false, false},
	}
	for _, c := range cases {
		start, ok := parseControlEnsureArgs(c.args)
		if start != c.start || ok != c.ok {
			t.Errorf("%v: got (%v,%v), want (%v,%v)", c.args, start, ok, c.start, c.ok)
		}
	}
}

func TestControlRuntimeOptionsAutoStart(t *testing.T) {
	old := controlAutoStart
	t.Cleanup(func() { controlAutoStart = old })
	controlAutoStart = false
	if controlRuntimeOptions().AutoStart {
		t.Fatal("AutoStart must default to false")
	}
	controlAutoStart = true
	if !controlRuntimeOptions().AutoStart {
		t.Fatal("--start must plumb AutoStart through")
	}
}
