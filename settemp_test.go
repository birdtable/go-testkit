package testkit

import (
	"os"
	"testing"
)

// SetTemp sets TMPDIR, TMP and TEMP, so os.TempDir is the folder on every system, and the end of the
// test puts each back.
//
// What it costs when this fails: a test that moves the temp folder moves it on one system alone, and
// passes or fails there for another reason than it says.
func TestSetTempSetsEveryTempNameAndTheTestsEndPutsThemBack(t *testing.T) { //nolint:paralleltest // serial: SetTemp sets the process's temp variables, which every test reads
	names := []string{"TMPDIR", "TMP", "TEMP"}
	read := func() (got []string) {
		for _, k := range names {
			v, ok := os.LookupEnv(k)
			if !ok {
				v = "(unset)"
			}
			got = append(got, v)
		}
		return got
	}
	before, dir := read(), t.TempDir()
	t.Run("set", func(t *testing.T) {
		SetTemp(t, dir)
		for i, v := range read() {
			if v != dir {
				t.Errorf("%s = %q, want %q", names[i], v, dir)
			}
		}
		if got := os.TempDir(); got != dir {
			t.Errorf("os.TempDir() = %q, want %q", got, dir)
		}
	})
	for i, v := range read() {
		if v != before[i] {
			t.Errorf("after the test %s = %q, want %q", names[i], v, before[i])
		}
	}
}
