package gate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// steps are a gate's steps for the tests of Run: one that writes a line to each stream, one red,
// one that refuses its arguments, and one that fails with an error of its own.
func steps() map[string]Step {
	return map[string]Step{
		"say": func(_ context.Context, _ []string, stdout, stderr io.Writer) error {
			fmt.Fprintln(stdout, "out")
			fmt.Fprintln(stderr, "err")
			return nil
		},
		"red":    func(context.Context, []string, io.Writer, io.Writer) error { return ErrRed },
		"usage":  func(context.Context, []string, io.Writer, io.Writer) error { return ErrUsage },
		"broken": func(context.Context, []string, io.Writer, io.Writer) error { return errors.New("planted") },
		"none":   func(_ context.Context, args []string, _, stderr io.Writer) error { return NoArgs("none", args, stderr) },
		"nil":    nil,
	}
}

// What it costs when this fails: a step given a word it does not know, or arguments it does not
// take, passes and checks nothing; or a red step, or one that could not finish, exits 0.
func TestRunExitsZeroOneOrTwoByWhatTheStepSaid(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		args []string
		want int
		said string
	}{
		{nil, 2, "a step is the first argument: broken, nil, none, red, say, usage"},
		{[]string{"nope"}, 2, `no step "nope"`},
		{[]string{"nil"}, 2, `no step "nil"`},
		{[]string{"usage"}, 2, ""},
		{[]string{"none", "x"}, 2, `none takes no arguments, and was given ["x"]`},
		{[]string{"none"}, 0, ""},
		{[]string{"red"}, 1, ""},
		{[]string{"broken"}, 1, "gate: broken: planted"},
		{[]string{"say"}, 0, "err"},
		{[]string{"-top"}, 2, `no step "-top"`},
	} {
		var out, errs bytes.Buffer
		if code := Run(context.Background(), steps(), c.args, &out, &errs); code != c.want || !strings.Contains(errs.String(), c.said) {
			t.Errorf("Run(%q) exited %d and said %q, and want %d and %q", c.args, code, &errs, c.want, c.said)
		}
	}
}

// What it costs when this fails: a -top that names no folder runs the step in the folder the gate
// started in, and reads another tree's files.
func TestRunWithATopThatIsNoFolderIsRed(t *testing.T) {
	t.Parallel()
	var out, errs bytes.Buffer
	missing := filepath.Join(t.TempDir(), "missing")
	if code := Run(context.Background(), steps(), []string{"-top", missing, "say"}, &out, &errs); code != 1 || out.Len() != 0 {
		t.Errorf("Run with -top %s exited %d and printed %q, and want 1 and no step run: %s", missing, code, &out, &errs)
	}
}

// failing is a stream whose every write fails, as a closed pipe's or a full disk's does.
type failing struct{}

func (failing) Write([]byte) (int, error) { return 0, errors.New("planted: the stream is closed") }

// What it costs when this fails: a step that held passes though a line it wrote, its verdict or its
// reason, was never written, so a step's unchecked prints would let a lost line pass.
func TestALineTheGateCouldNotWriteTurnsItsExitRed(t *testing.T) {
	t.Parallel()
	buf := func(b *bytes.Buffer) io.Writer { return b }
	fail := func(*bytes.Buffer) io.Writer { return failing{} }
	for _, c := range []struct {
		name           string
		step           string
		stdout, stderr func(*bytes.Buffer) io.Writer
		want           int
		said           string
	}{
		{"both written", "say", buf, buf, 0, ""},
		{"stdout lost", "say", fail, buf, 1, "a line to stdout was not written"},
		{"stderr lost", "say", buf, fail, 1, ""},
		{"red stays red", "red", fail, fail, 1, ""},
		{"usage stays usage", "usage", fail, fail, 2, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var out, errs bytes.Buffer
			if code := Run(context.Background(), steps(), []string{c.step}, c.stdout(&out), c.stderr(&errs)); code != c.want {
				t.Errorf("Run exited %d, and want %d: %s%s", code, c.want, &out, &errs)
			}
			if !strings.Contains(errs.String(), c.said) {
				t.Errorf("stderr is %q, and want it to say %q", &errs, c.said)
			}
		})
	}
}

// What it costs when this fails: a child the gate starts writes through a pipe of the gate's that
// drops its lines, or writes a file the gate was not given in place of the gate's own stream.
func TestChildIsTheFileItselfOnlyWhereTheGatesStreamIsOne(t *testing.T) {
	t.Parallel()
	f, err := os.Create(filepath.Join(t.TempDir(), "stream"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if got := Child(&kept{w: f}); got != io.Writer(f) {
		t.Errorf("Child of a kept file is %T, and want the file itself", got)
	}
	var b bytes.Buffer
	if k := (&kept{w: &b}); Child(k) != io.Writer(k) {
		t.Error("Child of a kept buffer is not the kept writer")
	}
	if Child(f) != io.Writer(f) {
		t.Error("Child of a file the gate did not keep is not that file")
	}
}

// What it costs when this fails: a lint that failed for one system passes, or its lines go unsaid.
func TestReportIsRedForAnyFailedResultAndNamesItsSystem(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	systems := []string{"linux", "darwin", "windows"}
	err := Report(&out, "lint", systems, []Result{{}, {Out: []byte("x.go:1: bad\n"), Err: errors.New("exit status 1")}, {Out: []byte("note\n")}})
	if !errors.Is(err, ErrRed) {
		t.Errorf("Report with a failed result is %v, and want ErrRed", err)
	}
	for _, want := range []string{"lint: darwin\nx.go:1: bad\n", "lint: darwin: exit status 1\n", "lint: windows\nnote\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("Report printed %q, and want %q in it", &out, want)
		}
	}
	if strings.Contains(out.String(), "lint: linux") {
		t.Errorf("Report printed %q, and want nothing for linux, which printed nothing and passed", &out)
	}
	out.Reset()
	if err := Report(&out, "lint", systems, []Result{{}, {}, {}}); err != nil || out.Len() != 0 {
		t.Errorf("Report of three clean results is %v and printed %q, and want nil and nothing", err, &out)
	}
}

// What it costs when this fails: a child that ran and failed passes as a gate's own error, printed
// twice, or a child that could not start passes as a red whose reason nobody said.
func TestExitedIsRedForAChildThatRanAndFailed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	if err := Exited(Command(ctx, nil, "go", "env", "-nope").Run()); !errors.Is(err, ErrRed) {
		t.Errorf("Exited of go env -nope is %v, and want ErrRed", err)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if err := Exited(Command(ctx, nil, missing).Run()); err == nil || errors.Is(err, ErrRed) {
		t.Errorf("Exited of a program that is not there is %v, and want its own error", err)
	}
	if err := Exited(Command(ctx, nil, "go", "env", "GOOS").Run()); err != nil {
		t.Errorf("Exited of go env GOOS is %v, and want nil", err)
	}
	if _, err := Git(ctx); err == nil {
		t.Error("Git with no arguments is nil, and want an error")
	}
}
