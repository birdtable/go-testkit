package shards

import (
	"os"
	"testing"
)

func TestSame(t *testing.T) { t.Logf("ran %s in %d, short %t", t.Name(), os.Getpid(), testing.Short()) }
