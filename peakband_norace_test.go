//go:build !race

package testkit

// A build without the race detector: the band's top is four times what the child touched, as the
// released promise says.
const (
	raceDetector = false
	peakTimes    = 4
)
