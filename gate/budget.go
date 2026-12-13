package gate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Budget is the budget step of a repository's tiers: it times a tier and has hatch budget, pinned
// in the repository's tools/hatch.mod, hold the elapsed seconds to the tier's row of budgets.yaml.
// hatch holds no policy, so Budget holds it: which row applies on this kind of host, and which tiers
// a loaded host excuses. Its zero value is go-shell's policy, which go-run's and go-console's were
// in other shapes.
//
// A row applies by the kind of host, in this order:
//
//   - on a hosted runner (GITHUB_ACTIONS is set), none, for any tier, on any kind of host: its job's
//     timeout holds it, and a hosted macOS runner is darwin-arm64 too;
//   - on the kind of host budgets.yaml names on its one host line, <tier>-budget;
//   - for the release tier on a kind of host of SessionHosts, release-budget-session;
//   - elsewhere none, and the step prints the time and why no row applies.
//
// A kind of host is <goos>-<goarch> as Go names them. budgets.yaml's host line may also spell it as
// `uname -sm` does, its words joined with a dash (Darwin-arm64, Linux-x86_64), which go-run's,
// go-console's and go-testkit's do; the two spellings name the same kind of host.
//
// GITHUB_ACTIONS is the one name from the environment that decides anything. A start, a load or a
// tier is never taken from a Task var or the caller's environment, which would be whatever the
// caller said, as `LOAD=16 git push`.
type Budget struct {
	// Tiers are the tiers the step times, as the Taskfile names them. Empty, they are pre-commit
	// and release.
	Tiers []string
	// Loaded are the tiers that pass past their budget, saying so, when the 1-minute load at their
	// start was above 15. A tier not listed fails past its budget at any load. Empty, it is
	// pre-commit alone.
	Loaded []string
	// SessionHosts are the kinds of host a release session runs on, where the release tier off a
	// hosted runner is held to release-budget-session. Empty, they are linux-amd64 and
	// windows-amd64.
	SessionHosts []string
}

func (b Budget) tiers() []string {
	if len(b.Tiers) == 0 {
		return []string{"pre-commit", "release"}
	}
	return b.Tiers
}

func (b Budget) loaded() []string {
	if len(b.Loaded) == 0 {
		return []string{"pre-commit"}
	}
	return b.Loaded
}

func (b Budget) sessionHosts() []string {
	if len(b.SessionHosts) == 0 {
		return []string{"linux-amd64", "windows-amd64"}
	}
	return b.SessionHosts
}

// The rows hatch reads in budgets.yaml: a key, a colon, spaces and whole seconds. A row's id is its
// key.
const (
	wallRow = `^(?P<id>[a-z-]+): *(?P<limit>[0-9]+) *$`
	advice  = "a tier over its budget is a speed bug to find; budgets.yaml has the budgets"
	// loadLimit is the 1-minute load above which a Loaded tier passes past its budget.
	loadLimit = "15"
)

// Step is the budget step, called by the Taskfile with the tier and the step in literal words and
// go-task's pid:
//
//	budget pre-commit start $$
//	budget pre-commit end $$
//
// start reads the 1-minute load with hatch, then writes the tier's start in seconds and that load
// to .task/budget/<tier>.<run>. The run is go-task's own pid, $$ in its interpreter: every command of
// one run has it, no run beside it does, and no caller's environment sets it, so two runs of one
// tier in one tree each time themselves. end reads that file, removes it, and holds the elapsed
// seconds to the tier's row. The load is read before the start, so hatch's first build is not
// timed.
func (b Budget) Step() Step {
	return func(ctx context.Context, args []string, stdout, stderr io.Writer) error {
		return b.on(stdout, stderr).run(ctx, args)
	}
}

// Hold holds tier, which started at start in seconds since the epoch with the 1-minute load load
// ("" where the host gave none), to its row, as the end of Step does. It is for a gate that runs a
// tier's members itself and so knows its start, as go-console's tier step does.
func (b Budget) Hold(ctx context.Context, tier string, start int64, load string, stdout, stderr io.Writer) error {
	t := b.on(stdout, stderr)
	if !slices.Contains(b.tiers(), tier) {
		fmt.Fprintf(stderr, "gate: budget takes a tier, %s, and was given %q\n", strings.Join(b.tiers(), " or "), tier)
		return ErrUsage
	}
	if !loadShape.MatchString(load) {
		fmt.Fprintf(stderr, "budget: the load is '%s', and wants a load such as 3.21, or none\n", load)
		return ErrUsage
	}
	return t.hold(ctx, tier, start, load)
}

// Load is the 1-minute load as hatch reads it, or "" where there is none (Windows) or hatch fails,
// whose lines are dropped.
func Load(ctx context.Context) string {
	return load(ctx, ".")
}

// timer is one budget step's world: where it reads and writes, and the kind of host it runs on.
// on fills it from the machine; a test, from its own.
type timer struct {
	Budget
	top     string // the repository's top: hatch runs there
	budgets string // budgets.yaml, under top or absolute
	starts  string // the folder of the start files, under top or absolute
	host    string // the kind of host, <os>-<arch> as Go names them
	hosted  bool   // GITHUB_ACTIONS is set: a hosted runner
	now     func() time.Time
	stdout  io.Writer
	stderr  io.Writer
}

func (b Budget) on(stdout, stderr io.Writer) *timer {
	return &timer{
		Budget:  b,
		top:     ".",
		budgets: "budgets.yaml",
		starts:  filepath.Join(".task", "budget"),
		host:    runtime.GOOS + "-" + runtime.GOARCH,
		hosted:  os.Getenv("GITHUB_ACTIONS") != "",
		now:     time.Now,
		stdout:  stdout,
		stderr:  stderr,
	}
}

func (t *timer) run(ctx context.Context, args []string) error {
	// The start file's name is made of the step's own words, the tier as Tiers spells it and the run
	// as a number, never of an argument's text, so no argument names a path.
	tier := ""
	if len(args) >= 2 {
		for _, w := range t.tiers() {
			if w == args[0] {
				tier = w
			}
		}
	}
	if tier == "" {
		fmt.Fprintf(t.stderr, "gate: budget takes a tier, %s, then start or end with the run, and was given %q\n", strings.Join(t.tiers(), " or "), args)
		return ErrUsage
	}
	which := args[1]
	switch which {
	case "start", "end":
		// The run is go-task's pid, one argument of whole digits that fits 64 bits. Joined, two
		// arguments hold a space, which wholeNumber refuses as it refuses a leading 0, so 0 is no run.
		var run uint64
		if rest := strings.Join(args[2:], " "); wholeNumber(rest) {
			if n, err := strconv.ParseUint(rest, 10, 64); err == nil {
				run = n
			}
		}
		if run == 0 {
			fmt.Fprintf(t.stderr, "gate: budget %s %s takes the run, go-task's pid ($$), and was given %q\n", tier, which, args[2:])
			return ErrUsage
		}
		f := filepath.Join(t.starts, tier+"."+strconv.FormatUint(run, 10))
		if which == "start" {
			return t.start(ctx, f)
		}
		return t.end(ctx, tier, f)
	}
	fmt.Fprintf(t.stderr, "gate: budget's step is %q, and wants start or end\n", which)
	return ErrUsage
}

// wholeNumber is whether s is whole digits with no leading 0, which a shell's $(( )) and hatch's
// --since would read as octal.
func wholeNumber(s string) bool {
	if s == "" || s[0] == '0' {
		return false
	}
	return strings.Trim(s, "0123456789") == ""
}

// loadShape is a load as hatch prints one, digits with one dot inside, or nothing, so no spelling a
// number parser reads (1e9, 0x20) passes for a load.
var loadShape = regexp.MustCompile(`^([0-9]+(\.[0-9]+)?)?$`)

// path is p under the top, or p when it is absolute, cleaned.
func (t *timer) path(p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(t.top, p))
}

// hatch runs hatch budget with args at the top, its lines going to the step's.
func (t *timer) hatch(ctx context.Context, args ...string) error {
	c := Command(ctx, nil, "go", append([]string{"tool", "-modfile=tools/hatch.mod", "hatch", "budget"}, args...)...)
	c.Dir = t.top
	c.Stdout, c.Stderr = Child(t.stdout), Child(t.stderr)
	return Exited(c.Run())
}

// load is the 1-minute load as hatch reads it at top, or "".
func load(ctx context.Context, top string) string {
	var out bytes.Buffer
	c := Command(ctx, nil, "go", "tool", "-modfile=tools/hatch.mod", "hatch", "budget", "--load", "--window", "1")
	c.Dir = top
	c.Stdout = &out
	if c.Run() != nil {
		return ""
	}
	l := strings.TrimSpace(out.String())
	if !loadShape.MatchString(l) {
		return ""
	}
	return l
}

// start writes the tier's start in seconds and the load at it to f.
func (t *timer) start(ctx context.Context, f string) error {
	l := load(ctx, t.top)
	if err := os.MkdirAll(t.path(filepath.Dir(f)), 0o750); err != nil {
		return fmt.Errorf("the start's folder: %w", err)
	}
	if err := os.WriteFile(t.path(f), fmt.Appendf(nil, "%d %s\n", t.now().Unix(), l), 0o600); err != nil {
		return fmt.Errorf("writing the start: %w", err)
	}
	return nil
}

// readStart reads a start file: the start in whole seconds, then the load or nothing, and nothing
// more. Each field is checked before it is used.
func readStart(f string, data []byte) (int64, string, error) {
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, "", fmt.Errorf("%s gives no start, and wants whole seconds", f)
	}
	if !wholeNumber(fields[0]) {
		return 0, "", fmt.Errorf("%s gives the start as '%s', and wants whole seconds", f, fields[0])
	}
	start, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return 0, "", fmt.Errorf("%s gives the start as '%s', and wants whole seconds", f, fields[0])
	}
	l := ""
	if len(fields) > 1 {
		l = fields[1]
	}
	if !loadShape.MatchString(l) {
		return 0, "", fmt.Errorf("%s gives the load as '%s', and wants a load such as 3.21, or none", f, l)
	}
	if len(fields) > 2 {
		return 0, "", fmt.Errorf("%s has '%s' after the start and the load, and wants nothing more", f, strings.Join(fields[2:], " "))
	}
	return start, l, nil
}

// fileHost is the kind of host budgets.yaml names on its one host line, in Go's spelling.
func fileHost(budgets string, data []byte) (string, error) {
	var hosts []string
	for line := range strings.Lines(strings.ReplaceAll(string(data), "\r\n", "\n")) {
		if k, v, ok := strings.Cut(strings.TrimSuffix(line, "\n"), ":"); ok && k == "host" {
			hosts = append(hosts, strings.TrimSpace(v))
		}
	}
	if len(hosts) != 1 || hosts[0] == "" {
		return "", fmt.Errorf("%s names the kind of host on %d lines, and wants one host line", budgets, len(hosts))
	}
	return goHost(hosts[0]), nil
}

// goHost is a kind of host in Go's spelling: one `uname -sm` spells, as Darwin-arm64 or
// Linux-x86_64, is given as Go names it, and any other is given as it is.
func goHost(h string) string {
	sys, arch, ok := strings.Cut(h, "-")
	if !ok {
		return h
	}
	if s, ok := map[string]string{"Darwin": "darwin", "Linux": "linux", "Windows": "windows"}[sys]; ok {
		sys = s
	}
	if a, ok := map[string]string{"x86_64": "amd64", "aarch64": "arm64"}[arch]; ok {
		arch = a
	}
	return sys + "-" + arch
}

// endRow is the row a tier's end is held to, or "" where none applies, as Budget says.
func (b Budget) endRow(tier, host, named string, hosted bool) string {
	switch {
	case hosted:
		return ""
	case host == named:
		return tier + "-budget"
	case tier == "release" && slices.Contains(b.sessionHosts(), host):
		return "release-budget-session"
	}
	return ""
}

// endArgs are hatch budget's arguments for a tier's end held to row.
func (b Budget) endArgs(budgets, tier, row string, start int64, l string) []string {
	args := []string{"--budgets", budgets, "--row", wallRow, "--tier", row, "--since", strconv.FormatInt(start, 10), "--window", "1", "--noun", tier}
	if l != "" {
		args = append(args, "--load-before", l)
	}
	if slices.Contains(b.loaded(), tier) {
		args = append(args, "--limit", loadLimit, "--loaded-when", "before", "--excused", "passed at the load it started at")
	}
	return append(args, "--advice", advice)
}

// end reads the start file f, removes it, and holds the tier's elapsed seconds to its row.
func (t *timer) end(ctx context.Context, tier, f string) error {
	data, err := os.ReadFile(t.path(f))
	if errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(t.stderr, "budget: %s is missing, so %s has no start to time from\n", f, tier)
		return ErrRed
	}
	if err != nil {
		return fmt.Errorf("reading the start: %w", err)
	}
	if err := os.Remove(t.path(f)); err != nil {
		return fmt.Errorf("removing the start: %w", err)
	}
	start, l, err := readStart(f, data)
	if err != nil {
		fmt.Fprintf(t.stderr, "budget: %v\n", err)
		return ErrRed
	}
	return t.hold(ctx, tier, start, l)
}

// hold holds tier, started at start with load l, to its row.
func (t *timer) hold(ctx context.Context, tier string, start int64, l string) error {
	elapsed := t.now().Unix() - start
	if elapsed < 0 {
		fmt.Fprintf(t.stderr, "budget: %s started at %d, after now, so its time would be %ds\n", tier, start, elapsed)
		return ErrRed
	}
	named, err := t.named()
	if err != nil {
		return err
	}
	row := t.endRow(tier, t.host, named, t.hosted)
	if row == "" {
		at := ""
		if l != "" {
			at = " at load " + l
		}
		fmt.Fprintf(t.stdout, "%s took %ds%s; %s, so none applies\n", tier, elapsed, at, t.noBudget())
		return nil
	}
	return t.hatch(ctx, t.endArgs(t.budgets, tier, row, start, l)...)
}

// noBudget is why a tier ran with no row: a hosted runner, or a kind of host with none.
func (t *timer) noBudget() string {
	if t.hosted {
		return "no budget on a hosted runner (GITHUB_ACTIONS is set), whose job's timeout holds it"
	}
	return "no budget for this kind of host (" + t.host + ")"
}

// named is the kind of host budgets.yaml names.
func (t *timer) named() (string, error) {
	data, err := os.ReadFile(t.path(t.budgets))
	if err != nil {
		return "", fmt.Errorf("reading the budgets: %w", err)
	}
	return fileHost(t.budgets, data)
}
