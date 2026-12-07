//go:build race

package testkit

// A -race build: the race detector holds memory of its own in the child, so the band's top is eight
// times what the child touched.
const (
	raceDetector = true
	peakTimes    = 8
)
