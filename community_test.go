package main

import "testing"

func TestCommunityOrigin(t *testing.T) {
	for input, want := range map[string]string{
		"https://ladder.example.org/":    "https://ladder.example.org",
		"https://ladder.example.org:443": "https://ladder.example.org:443",
		"local":                          "", "http://ladder.example.org": "",
		"https://ladder.example.org/api": "", "https://user@ladder.example.org": "",
		"https://ladder.example.org/?": "", "https://ladder.example.org/#secret": "",
	} {
		got, err := communityOrigin(input)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("%s: got %q, err=%v, want %q", input, got, err, want)
		}
	}
}
