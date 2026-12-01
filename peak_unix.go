//go:build !darwin && !windows

package testkit

// maxrssUnit is the bytes in a unit of a rusage's Maxrss: Linux and the BSDs give it in KiB.
const maxrssUnit = 1024
