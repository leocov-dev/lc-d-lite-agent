package main

import (
	"fmt"
	"regexp"
	"strconv"
)

var semverRe = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)$`)

// dakboardRelease maps a release version (MAJOR.MINOR.PATCH) to the value
// sent as DAKboard's `release`. DAKboard stores it as a number with two
// decimals (like DAK OS 3.54), so it gets MAJOR.MM with the minor
// zero-padded and the patch dropped: 1.2.3 is 1.02. Anything else
// (dev builds, pre-releases, minor above 99) is 0.00.
func dakboardRelease(version string) string {
	m := semverRe.FindStringSubmatch(version)
	if m == nil {
		return "0.00"
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil || minor > 99 {
		return "0.00"
	}
	return fmt.Sprintf("%d.%02d", major, minor)
}
