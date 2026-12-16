// Command census prints the census of the standard library for the go on PATH: every identifier that
// differs by system, one a line, with why. It is package census's report, run from any folder:
//
//	go run github.com/birdtable/go-testkit/cmd/census
//	go run github.com/birdtable/go-testkit/cmd/census -C taskfile
//
// It runs the go tool in -C's folder (the current one by default) with GOTOOLCHAIN=local, GOWORK=off
// and CGO_ENABLED=0, so the census is of the go that runs and of no toolchain a go.mod there would
// switch to, and each go list in census.ListEnv too, so no GOFLAGS, go env file or workspace of the
// caller's reaches it. It reads go env GOROOT and GOVERSION, then census.Take with the GOROOT's files.
//
// stdout is the census's TSV: a line for each identifier, in name order, of four fields split by tabs,
// its name, its reasons joined by "; ", the doc sentence that matched and the name it reaches. stderr
// is one line, the toolchain and the counts: "go1.27.4: P packages and N identifiers read for 3
// ports; D differ by system".
//
// It is built on package census and the go tool, and adds their run for the go on PATH with the
// caller's toolchain switch, GOFLAGS, go env file and workspace shut out; the caller configures -C.
// It is a report, not a gate: it holds the list to no file. A module that keeps decisions on the list
// holds them itself, with census.Settled and census.Reaches.
//
// cmd/apigate is its other side: the gate that a module's own systems differ only as it declares.
//
// The exit code is 0 when the census is printed, 1 when the go tool fails, a file does not parse or
// the census read no port or no identifier, and 2 for arguments it does not take.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/birdtable/go-testkit/census"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

// goEnv is the environment every go command of the census runs in, after the caller's: the go on PATH,
// with no workspace and cgo off.
func goEnv() []string { return []string{"GOTOOLCHAIN=local", "GOWORK=off", "CGO_ENABLED=0"} }

// run is the command: args are its arguments, the TSV goes to stdout and every other line to stderr.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("census", flag.ContinueOnError)
	set.SetOutput(stderr)
	dir := set.String("C", ".", "the `folder` the go tool runs in")
	if err := set.Parse(args); err != nil {
		return 2
	}
	if set.NArg() != 0 {
		if _, err := fmt.Fprintf(stderr, "census: takes no arguments but -C, and was given %q\n", set.Args()); err != nil {
			return 2
		}
		return 2
	}
	goTool := inDir(*dir)
	env, err := goTool(ctx, nil, "env", "GOROOT", "GOVERSION")
	if err != nil {
		return failed(stderr, err)
	}
	root, version, ok := strings.Cut(strings.TrimSpace(string(env)), "\n")
	if !ok || strings.TrimSpace(root) == "" || strings.TrimSpace(version) == "" {
		return failed(stderr, fmt.Errorf("go env GOROOT GOVERSION gave %q, not two lines", env))
	}
	c, err := census.Take(ctx, goTool, os.DirFS(strings.TrimSpace(root)))
	if err != nil {
		return failed(stderr, err)
	}
	if _, err := io.WriteString(stdout, c.TSV()); err != nil {
		return failed(stderr, err)
	}
	_, err = fmt.Fprintf(stderr, "%s: %d packages and %d identifiers read for %d ports; %d differ by system\n",
		strings.TrimSpace(version), c.Packages, c.Read, len(c.Ports), len(c.Differ))
	if err != nil {
		return 1
	}
	return 0
}

// failed says why the census stopped, and is the exit code for it.
func failed(stderr io.Writer, err error) int {
	if _, werr := fmt.Fprintf(stderr, "census: %v\n", err); werr != nil {
		return 1
	}
	return 1
}

// inDir is the go on PATH run in dir, under the caller's environment with goEnv and then the census's
// own variables after it. A failure carries what go wrote to stderr.
func inDir(dir string) census.Go {
	return func(ctx context.Context, env []string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "go", args...) //nolint:gosec // G204: the go on PATH, with census's own arguments
		cmd.Dir = dir
		cmd.Env = append(append(os.Environ(), goEnv()...), env...)
		var errOut bytes.Buffer
		cmd.Stderr = &errOut
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("go %s: %w\n%s", strings.Join(args, " "), err, strings.TrimSpace(errOut.String()))
		}
		return out, nil
	}
}
