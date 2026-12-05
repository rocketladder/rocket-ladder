package main

import (
	"regexp"
	"strconv"
)

const appVersion = "1.0.26"

var releaseTag = regexp.MustCompile(`^v?([0-9]{1,6})\.([0-9]{1,6})\.([0-9]{1,6})$`)

func newerVersion(tag, current string) bool {
	candidate, installed := releaseTag.FindStringSubmatch(tag), releaseTag.FindStringSubmatch(current)
	if candidate == nil || installed == nil {
		return false
	}
	for i := 1; i < len(candidate); i++ {
		a, _ := strconv.Atoi(candidate[i])
		b, _ := strconv.Atoi(installed[i])
		if a != b {
			return a > b
		}
	}
	return false
}
