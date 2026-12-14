//go:build !linux

package testkit

// askPeak asks the child for nothing outside Linux: the peak is read from the system, by holdPeak.
func askPeak([]string) (entry string, read func() (int64, error), done func(), err error) {
	return "", nil, func() {}, nil
}

// reportPeak does nothing outside Linux, where no child is asked for a report.
func reportPeak(_, _ []string) func() { return func() {} }
