//go:build !darwin

package testkit

// footprintGiven is whether the system gives a peak physical footprint: Linux and Windows do not.
const footprintGiven = false
