package gate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

// ErrRed is a step that did not hold, whose reason it has already said. Run gives 1 for it.
var ErrRed = errors.New("gate: red")

// ErrUsage is a step given arguments it does not take, which it has already said. Run gives 2 for
// it.
var ErrUsage = errors.New("gate: usage")

// Step is one step of a gate: its arguments after its name, and where its lines go. It is nil when
// the step holds, ErrRed or ErrUsage (or an error wrapping one) when it has said why it does not,
// and any other error when it could not finish, which Run prints.
type Step func(ctx context.Context, args []string, stdout, stderr io.Writer) error

// Run runs the step args names, from steps, and gives the exit code: 0 when it holds, 1 when it
// does not or could not finish, and 2 for a step it does not know or arguments the step does not
// take. Arguments that open with -top and a folder run the step in that folder, the repository's
// top. A gate command's main hands it a context that ends at an interrupt, os.Args[1:] and the
// process's streams, and exits with the code it gives.
//
// Every line the gate writes goes through a writer that keeps its first failed write, and a step
// that held but whose lines were not all written exits 1, as a red: a line the gate could not write
// is never let pass as written, even by a step that did not check it.
func Run(ctx context.Context, steps map[string]Step, args []string, stdout, stderr io.Writer) int {
	out, errs := &kept{w: stdout}, &kept{w: stderr}
	err := runStep(ctx, steps, args, out, errs)
	if lost := out.failed(); err == nil && lost != nil {
		err = fmt.Errorf("a line to stdout was not written, so the step is red: %w", lost)
	}
	if err != nil && !errors.Is(err, ErrRed) && !errors.Is(err, ErrUsage) {
		err = say(errs, ErrRed, "gate: %v\n", err)
	}
	switch {
	case errors.Is(err, ErrUsage):
		return 2
	case err != nil, errs.failed() != nil:
		return 1
	default:
		return 0
	}
}

// runStep runs the step args names, in the folder -top names, and gives its error, an error that
// could not finish led by the step's name.
func runStep(ctx context.Context, steps map[string]Step, args []string, stdout, stderr io.Writer) error {
	if len(args) >= 2 && args[0] == "-top" {
		if err := os.Chdir(args[1]); err != nil {
			return say(stderr, ErrRed, "gate: %v\n", err)
		}
		args = args[2:]
	}
	if len(args) == 0 {
		return say(stderr, ErrUsage, "gate: a step is the first argument: %s\n", strings.Join(names(steps), ", "))
	}
	s, ok := steps[args[0]]
	if !ok || s == nil {
		return say(stderr, ErrUsage, "gate: no step %q\n", args[0])
	}
	err := s(ctx, args[1:], stdout, stderr)
	if err != nil && !errors.Is(err, ErrRed) && !errors.Is(err, ErrUsage) {
		return fmt.Errorf("%s: %w", args[0], err)
	}
	return err
}

// say writes a line to w and gives err, joined with the write's error where the write failed: a
// step says why it is red and returns what the write did with it.
func say(w io.Writer, err error, format string, a ...any) error {
	if _, werr := fmt.Fprintf(w, format, a...); werr != nil {
		return errors.Join(err, werr)
	}
	return err
}

// names are the steps' names in order.
func names(steps map[string]Step) []string {
	var n []string
	for k := range steps {
		n = append(n, k)
	}
	slices.Sort(n)
	return n
}

// kept is one of the gate's streams. It keeps the first write that failed, for Run to read.
type kept struct {
	w   io.Writer
	mu  sync.Mutex
	err error
}

func (k *kept) Write(p []byte) (int, error) {
	n, err := k.w.Write(p)
	if err != nil {
		k.mu.Lock()
		if k.err == nil {
			k.err = err
		}
		k.mu.Unlock()
		return n, fmt.Errorf("writing the gate's output: %w", err)
	}
	return n, nil
}

// failed is the first write that failed, or nil.
func (k *kept) failed() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.err
}

// Child is w as a child's stdout or stderr: the file itself where w is a stream Run gave a step and
// that stream is a file, so the child writes it with no pipe of the gate's between, as with no gate
// at all, and a write of its own that fails is the child's to say and exit on; w where not.
func Child(w io.Writer) io.Writer {
	if k, ok := w.(*kept); ok {
		if f, ok := k.w.(*os.File); ok {
			return f
		}
	}
	return w
}

// Command is name with args, run with env set over the gate's own environment, in the gate's
// folder unless its Dir is set. A child still running when ctx ends is killed, and its pipes are
// let go a second after.
func Command(ctx context.Context, env []string, name string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, name, args...)
	c.Env = append(c.Environ(), env...)
	c.WaitDelay = time.Second
	return c
}

// Exited is ErrRed for a child that ran and exited other than 0, whose lines have said why, and err
// itself for one that could not start, or nil, which the gate prints.
func Exited(err error) error {
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		return ErrRed
	}
	return err
}

// Tool is the path of a pinned tool, built from tools/<name>.mod by go tool, by its own name.
func Tool(ctx context.Context, name string) (string, error) {
	out, err := Command(ctx, []string{"CGO_ENABLED=0"}, "go", "tool", "-modfile=tools/"+name+".mod", "-n", name).Output()
	if err != nil {
		return "", fmt.Errorf("go tool -n %s: %w", name, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// NoArgs refuses any argument, for a step that takes none: it says so on stderr and is ErrUsage.
func NoArgs(name string, args []string, stderr io.Writer) error {
	if len(args) != 0 {
		return say(stderr, ErrUsage, "gate: %s takes no arguments, and was given %q\n", name, args)
	}
	return nil
}

// Git is git's stdout for args in the gate's folder, in the C locale, so its words are the ones a
// step reads; a failure carries what git said on stderr.
func Git(ctx context.Context, args ...string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("git: no arguments")
	}
	c := Command(ctx, []string{"LC_ALL=C"}, "git", args...)
	var said strings.Builder
	c.Stderr = &said
	out, err := c.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(said.String()))
	}
	return string(out), nil
}

// Result is one child's end: what it printed and whether it failed.
type Result struct {
	Out []byte
	Err error
}

// Together runs bin with args once for each of systems, all at once, in dir (the gate's folder
// when ""), each with CGO_ENABLED=0 and GOOS the system, and gives each its output and its error, in
// the order of systems. It is how a step lints for the three systems side by side.
func Together(ctx context.Context, bin, dir string, systems []string, args ...string) []Result {
	res := make([]Result, len(systems))
	var wg sync.WaitGroup
	for i, goos := range systems {
		wg.Go(func() {
			c := Command(ctx, []string{"CGO_ENABLED=0", "GOOS=" + goos}, bin, args...)
			c.Dir = dir
			out, err := c.CombinedOutput()
			res[i] = Result{out, err}
		})
	}
	wg.Wait()
	return res
}

// Report prints each result that printed or failed, led by name and its system, and is ErrRed if
// any of them failed, joined with the error of any line it could not write.
func Report(stdout io.Writer, name string, systems []string, res []Result) error {
	var err error
	for i, r := range res {
		if len(r.Out) != 0 || r.Err != nil {
			err = errors.Join(err, say(stdout, nil, "%s: %s\n%s", name, systems[i], r.Out))
		}
		if r.Err != nil {
			err = errors.Join(err, say(stdout, ErrRed, "%s: %s: %v\n", name, systems[i], r.Err))
		}
	}
	return err
}
