package testkit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A package whose tests look tool up on PATH stands in for it with its own test binary. In that
// package testMain is func TestMain(m *testing.M), and standIn does what the tests need of tool.
func ExampleSelfOnPath() {
	standIn := func(args []string) (code int) { return len(args) }
	testMain := func(m *testing.M) {
		// A start of tool comes here first. Its name decides, before Main, so it runs no test.
		if strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "tool" {
			os.Exit(standIn(os.Args[1:]))
		}
		// In a package of your own these are testkit.Main and testkit.SelfOnPath.
		code, err := Main(m, SelfOnPath("tool"))
		if err != nil {
			panic(err)
		}
		os.Exit(code)
	}
	_ = testMain
}
