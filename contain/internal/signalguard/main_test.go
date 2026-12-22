package signalguard_test

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/contain/internal/signalguard"
)

func TestMain(m *testing.M) {
	if err := signalguard.Check(); err != nil {
		panic(err)
	}
	code, err := testkit.Main(m)
	if err != nil {
		panic(err)
	}
	os.Exit(code)
}
