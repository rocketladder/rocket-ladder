package main

import "testing"

func TestNewerRelease(t *testing.T) {
	for tag, want := range map[string]bool{
		"v1.0.0": false, "v0.9.9": false, "v1.0.1": true, "v1.10.0": true,
		"v2.0.0": true, "v2.0.0-beta": false, "latest": false,
	} {
		if got := newerVersion(tag, "1.0.0"); got != want {
			t.Errorf("%s: got %v, want %v", tag, got, want)
		}
	}
}
