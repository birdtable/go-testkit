// Package shards_test is what testkit's own tests of Shards split: SHARDS_LOG names the file each
// process of it adds a line to, and SHARDS_DO what one of its tests does beside passing.
package shards_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/internal/signalguard"
	"github.com/birdtable/go-testkit/testdata/shards"
)

// started is the line of one process: its id, its parent's, whether it was started as a child of
// Shards, and its arguments.
type started struct {
	PID, Parent int
	Child       bool
	Args        []string
}

func TestMain(m *testing.M) {
	_, child := os.LookupEnv("TESTKIT_SHARD_CHILD")
	if !child { // a child's parent has asked
		if err := signalguard.Check(); err != nil {
			panic(err)
		}
	}
	if slices.Contains(os.Args, "-test.list=.") {
		// No newline ends it, so the first name listed is lost to a reader that does not look past it.
		fmt.Print("TestMain sets up")
	}
	line, err := json.Marshal(started{os.Getpid(), os.Getppid(), child, os.Args[1:]})
	if err != nil {
		panic(err)
	}
	log, err := os.OpenFile(os.Getenv("SHARDS_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	if _, err := log.Write(append(line, '\n')); err != nil {
		panic(err)
	}
	if err := log.Close(); err != nil {
		panic(err)
	}
	if os.Getenv("SHARDS_DO") == "no main" {
		os.Exit(testkit.Shards(4, m).Run())
	}
	// The last is how go hands a fuzz worker its pipes on Windows. Main does not keep it by itself.
	code, err := testkit.Main(testkit.Shards(4, m), testkit.Keep("SHARDS_LOG", "SHARDS_DO", "GO_TEST_FUZZ_WORKER_HANDLES"))
	if err != nil {
		panic(err)
	}
	if os.Getenv("SHARDS_DO") == "swallow" {
		code = 0
	}
	if child && os.Getenv("SHARDS_DO") == "linger" && !slices.Contains(os.Args, "-test.list=.") {
		time.Sleep(45 * time.Second) // a cleanup that hangs, and that ends by itself where nothing ends it
	}
	os.Exit(code)
}

// ran says which process ran t, and fails it where the process, and so a program it starts, holds a
// variable of Shards.
func ran(t *testing.T) {
	t.Helper()
	t.Logf("ran %s in %d, short %t", t.Name(), os.Getpid(), testing.Short())
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "TESTKIT_SHARD") {
			t.Errorf("a test sees %s", kv)
		}
	}
}

func TestA(t *testing.T) {
	ran(t)
	if shards.Covered() != 1 {
		t.Error("Covered is not 1")
	}
}

func TestB(t *testing.T) { ran(t) }

func TestC(t *testing.T) {
	ran(t)
	switch os.Getenv("SHARDS_DO") {
	case "fail", "swallow":
		t.Fatal("TestC fails as it was told")
	case "exit":
		os.Exit(0)
	case "hang":
		<-t.Context().Done()
	case "rerun":
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		code, out, err := testkit.Rerun(ctx, 1<<20, "be a child")
		if code != 0 || err != nil {
			t.Fatalf("the rerun: %d, %v\n%s", code, err, out)
		}
	}
}

func TestTheHelperRunsOnlyWhenRerun(t *testing.T) { ran(t) }

func TestD(t *testing.T) {
	ran(t)
	t.Run("sub", func(t *testing.T) { ran(t) })
}

func TestE(t *testing.T) { ran(t) }

// TestSame has a namesake in the package's own tests.
func TestSame(t *testing.T) { ran(t) }

func FuzzSeeds(f *testing.F) {
	f.Add("a seed")
	f.Fuzz(func(t *testing.T, _ string) { ran(t) })
}

func BenchmarkNothing(b *testing.B) {
	for b.Loop() {
	}
}

func ExampleCovered() {
	fmt.Println(shards.Covered())
	// Output: 1
}
