package gate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// What it costs when this fails: a budget step given a tier, a step or a run it does not know times
// nothing, or times a run by a start another run wrote.
func TestBudgetRefusesATierStepOrRunItDoesNotKnow(t *testing.T) {
	t.Parallel()
	all := map[string]Step{"budget": Budget{}.Step()}
	for _, args := range [][]string{
		{"budget"}, {"budget", "pre-commit"}, {"budget", "nope", "start", "1"}, {"budget", "", "start", "1"},
		{"budget", "pre-commit", "stop", "1"}, {"budget", "pre-commit", "start"}, {"budget", "release", "end"},
		{"budget", "pre-commit", "start", "0"}, {"budget", "pre-commit", "start", "012"}, {"budget", "pre-commit", "start", "x1"},
		{"budget", "pre-commit", "end", "-1"}, {"budget", "pre-commit", "start", "1", "2"}, {"budget", "pre-push", "start", "1"}, {"budget", "pre-commit", "cpu"},
		{"budget", "pre-commit", "start", "1 2"}, {"budget", "pre-commit", "end", "../1"}, {"budget", "pre-commit", "start", "18446744073709551616"},
	} {
		var out, errs bytes.Buffer
		if code := Run(context.Background(), all, args, &out, &errs); code != 2 {
			t.Errorf("Run(%q) exited %d, and want 2: %s%s", args, code, &out, &errs)
		}
	}
	other := map[string]Step{"budget": Budget{Tiers: []string{"pre-push"}}.Step()}
	var out, errs bytes.Buffer
	if code := Run(context.Background(), other, []string{"budget", "pre-commit", "start", "1"}, &out, &errs); code != 2 || !strings.Contains(errs.String(), "takes a tier, pre-push,") {
		t.Errorf("a budget of the tier pre-push given pre-commit exited %d and said %q, and want 2 and its own tier", code, &errs)
	}
}

// What it costs when this fails: a tier is held to another kind of host's budget, a release session
// goes unheld, or a hosted runner, whose step's timeout holds it, fails on a session's budget or, as a
// hosted macOS runner is darwin-arm64, on the named host's.
func TestEndRowIsTheHostsOwn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		tier, host string
		hosted     bool
		want       string
	}{
		{"pre-commit", "darwin-arm64", false, "pre-commit-budget"},
		{"release", "darwin-arm64", false, "release-budget"},
		{"release", "darwin-arm64", true, ""},
		{"pre-commit", "darwin-arm64", true, ""},
		{"pre-push", "darwin-arm64", true, ""},
		{"release", "linux-arm64", true, ""},
		{"release", "linux-amd64", false, "release-budget-session"},
		{"release", "windows-amd64", false, "release-budget-session"},
		{"release", "linux-amd64", true, ""},
		{"release", "windows-amd64", true, ""},
		{"release", "linux-arm64", false, ""},
		{"release", "windows-arm64", false, ""},
		{"release", "darwin-amd64", false, ""},
		{"pre-commit", "linux-amd64", false, ""},
		{"pre-commit", "windows-amd64", false, ""},
	} {
		if got := (Budget{}).endRow(c.tier, c.host, "darwin-arm64", c.hosted); got != c.want {
			t.Errorf("endRow(%s, %s, hosted %v) is %q, and want %q", c.tier, c.host, c.hosted, got, c.want)
		}
	}
	own := Budget{SessionHosts: []string{"linux-arm64"}}
	if got := own.endRow("release", "linux-arm64", "darwin-arm64", false); got != "release-budget-session" {
		t.Errorf("SessionHosts linux-arm64 holds a release there to %q, and want release-budget-session", got)
	}
	if got := own.endRow("release", "linux-amd64", "darwin-arm64", false); got != "" {
		t.Errorf("SessionHosts linux-arm64 holds a release on linux-amd64 to %q, and want none: the list is the caller's, not added to", got)
	}
}

// What it costs when this fails: a tier a loaded host should not excuse passes past its budget, or
// one it should fails though the host was busy at its start.
func TestOnlyALoadedTierIsExcusedByTheLoad(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		b     Budget
		tier  string
		loose bool
	}{
		{Budget{}, "pre-commit", true},
		{Budget{}, "release", false},
		{Budget{Tiers: []string{"pre-commit", "pre-push"}, Loaded: []string{"pre-push"}}, "pre-push", true},
		{Budget{Tiers: []string{"pre-commit", "pre-push"}, Loaded: []string{"pre-push"}}, "pre-commit", false},
	} {
		args := c.b.endArgs("budgets.yaml", c.tier, c.tier+"-budget", 1764000000, "3.2")
		if got := slices.Contains(args, "--loaded-when"); got != c.loose {
			t.Errorf("endArgs for %s with Loaded %q excuses a loaded host: %v, and want %v: %q", c.tier, c.b.Loaded, got, c.loose, args)
		}
		if !slices.Contains(args, "--load-before") {
			t.Errorf("endArgs for %s left out the load read at its start: %q", c.tier, args)
		}
	}
}

// What it costs when this fails: a start file edited or cut short times the tier from a start it
// never had, or excuses it by a load it never read.
func TestReadStartTakesAStartAndALoadAndNothingMore(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		data, load string
		start      int64
	}{
		{"1764000000 3.21\n", "3.21", 1764000000},
		{"1764000000 16\n", "16", 1764000000},
		{"1764000000 \n", "", 1764000000},
		{"1764000000", "", 1764000000},
	} {
		start, load, err := readStart("f", []byte(c.data))
		if err != nil || start != c.start || load != c.load {
			t.Errorf("readStart(%q) is %d, %q, %v, and want %d, %q", c.data, start, load, err, c.start, c.load)
		}
	}
	for _, data := range []string{"", "\n", "0 1.0", "01764000000 1.0", "x 1.0", "-5 1.0", "1764000000 1e9", "1764000000 0x20",
		"1764000000 .5", "1764000000 5.", "1764000000 1.2.3", "1764000000 1.0 more", "1764000000 1.0\nmore", "99999999999999999999 1.0"} {
		if _, _, err := readStart("f", []byte(data)); err == nil {
			t.Errorf("readStart(%q) took it, and want an error", data)
		}
	}
}

// What it costs when this fails: budgets.yaml with no host line, or two, holds every host to no
// budget, or to the first line's; or a host line spelled as uname spells it (go-run's, go-console's)
// names no kind of host Go runs on, so the named host is never held to its budget.
func TestFileHostWantsOneHostLineInEitherSpelling(t *testing.T) {
	t.Parallel()
	for data, want := range map[string]string{
		"# host: no\nhost: darwin-arm64\npre-commit-budget: 2\n": "darwin-arm64",
		"host: darwin-arm64\r\npre-commit-budget: 2\r\n":         "darwin-arm64",
		"host:linux-amd64":     "linux-amd64",
		"host: Darwin-arm64\n": "darwin-arm64",
		"host: Linux-x86_64\n": "linux-amd64",
		"host: Linux-aarch64":  "linux-arm64",
		"host: Windows-x86_64": "windows-amd64",
		"host: FreeBSD-amd64":  "FreeBSD-amd64",
		"host: darwin":         "darwin",
	} {
		if got, err := fileHost("b", []byte(data)); err != nil || got != want {
			t.Errorf("fileHost(%q) is %q, %v, and want %q", data, got, err, want)
		}
	}
	for _, data := range []string{"", "pre-commit-budget: 2\n", "host: a\nhost: b\n", "host: \n", " host: a\n"} {
		if got, err := fileHost("b", []byte(data)); err == nil {
			t.Errorf("fileHost(%q) is %q, and want an error", data, got)
		}
	}
}

// budgets writes a budgets.yaml naming host with every row at wall seconds, and gives its path.
func budgets(t *testing.T, host string, wall int) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "budgets.yaml")
	data := fmt.Sprintf("# a test's\nhost: %[2]s\npre-commit-budget: %[1]d\nrelease-budget: %[1]d\nrelease-budget-session: %[1]d\n", wall, host)
	if err := os.WriteFile(f, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

// testTimer is a budget step on host at go-testkit's top, whose tools/hatch.mod pins hatch, with
// budgets as its budgets.yaml, and starts in a folder of its own.
func testTimer(t *testing.T, b Budget, host string, hosted bool, budgets string) (*timer, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var out, errs bytes.Buffer
	tm := b.on(&out, &errs)
	tm.top, tm.budgets, tm.starts, tm.host, tm.hosted = "..", budgets, t.TempDir(), host, hosted
	return tm, &out, &errs
}

// What it costs when this fails: a tier past its budget passes, or one inside it fails, on a kind of
// host the budget step holds; or a kind of host with no budget is held to one. Each row is a real
// hatch budget, the elapsed seconds 5 against a budget of 1 and of 100, run for the three systems'
// hosts: the host is the step's, so every row runs on every system the test does. The named host is
// spelled as Go and as uname spell it.
func TestBudgetEndIsRedOverTheBudgetAndGreenInside(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		tier, host, named string
		hosted            bool
		row               string // the row hatch names, or "" for a host with none
	}{
		{"pre-commit", "darwin-arm64", "darwin-arm64", false, "pre-commit-budget"},
		{"release", "darwin-arm64", "Darwin-arm64", false, "release-budget"},
		{"release", "linux-amd64", "darwin-arm64", false, "release-budget-session"},
		{"release", "windows-amd64", "Darwin-arm64", false, "release-budget-session"},
		{"release", "linux-amd64", "darwin-arm64", true, ""},
		{"release", "darwin-arm64", "darwin-arm64", true, ""},
		{"pre-commit", "darwin-arm64", "Darwin-arm64", true, ""},
		{"pre-commit", "windows-amd64", "darwin-arm64", false, ""},
	} {
		for _, limit := range []int{1, 100} {
			t.Run(fmt.Sprintf("%s-%s-%s-hosted-%v-%d", c.tier, c.host, c.named, c.hosted, limit), func(t *testing.T) {
				t.Parallel()
				tm, out, errs := testTimer(t, Budget{}, c.host, c.hosted, budgets(t, c.named, limit))
				// As start does, read the load first, so hatch's first build, cold on a hosted runner,
				// is not inside the 5 seconds timed.
				load(context.Background(), tm.top)
				f := filepath.Join(tm.starts, c.tier+".7")
				if err := os.WriteFile(f, fmt.Appendf(nil, "%d\n", time.Now().Unix()-5), 0o600); err != nil {
					t.Fatal(err)
				}
				err := tm.run(context.Background(), []string{c.tier, "end", "7"})
				red := c.row != "" && limit == 1
				if red != errors.Is(err, ErrRed) || (!red && err != nil) {
					t.Errorf("end is %v, and want red %v: %s%s", err, red, out, errs)
				}
				if c.row == "" && !strings.Contains(out.String(), noBudgetLine(c.host, c.hosted)) {
					t.Errorf("end on %s, hosted %v, printed %q, and want the time with no budget: %q", c.host, c.hosted, out, noBudgetLine(c.host, c.hosted))
				}
				if c.row != "" && !strings.Contains(out.String()+errs.String(), c.row) {
					t.Errorf("end on %s printed %s%s, and want row %s", c.host, out, errs, c.row)
				}
				if red && !strings.Contains(errs.String(), advice) {
					t.Errorf("a red end printed %q, and want the advice", errs)
				}
				if _, err := os.Stat(f); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("end left its start file: %v", err)
				}
			})
		}
	}
}

// What it costs when this fails: a gate that runs its tier's members itself is held to no budget, or
// to one by a tier or a load no step of its own took.
func TestHoldIsTheEndOfAStartTheCallerTook(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var out, errs bytes.Buffer
	if err := (Budget{}).Hold(ctx, "pre-push", 1, "", &out, &errs); !errors.Is(err, ErrUsage) {
		t.Errorf("Hold of a tier it does not time is %v, and want ErrUsage: %s", err, &errs)
	}
	if err := (Budget{}).Hold(ctx, "pre-commit", 1, "1e9", &out, &errs); !errors.Is(err, ErrUsage) {
		t.Errorf("Hold of a load not shaped as hatch prints one is %v, and want ErrUsage: %s", err, &errs)
	}
	tm, tout, terrs := testTimer(t, Budget{}, "darwin-arm64", false, budgets(t, "Darwin-arm64", 1))
	load(ctx, tm.top)
	if err := tm.hold(ctx, "release", time.Now().Unix()-5, ""); !errors.Is(err, ErrRed) {
		t.Errorf("hold of a release 5s long against 1s is %v, and want red: %s%s", err, tout, terrs)
	}
}

// What it costs when this fails: a tier timed from no start, or from a start a second end already
// read, passes on no time at all.
func TestBudgetEndWithNoStartIsRed(t *testing.T) {
	t.Parallel()
	tm, out, errs := testTimer(t, Budget{}, "darwin-arm64", false, budgets(t, "darwin-arm64", 100))
	if err := tm.run(context.Background(), []string{"pre-commit", "end", "7"}); !errors.Is(err, ErrRed) || !strings.Contains(errs.String(), "has no start to time from") {
		t.Errorf("end with no start is %v, and want red: %s%s", err, out, errs)
	}
	f := filepath.Join(tm.starts, "pre-commit.7")
	if err := os.WriteFile(f, fmt.Appendf(nil, "%d\n", time.Now().Unix()+3600), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := tm.run(context.Background(), []string{"pre-commit", "end", "7"}); !errors.Is(err, ErrRed) || !strings.Contains(errs.String(), "after now") {
		t.Errorf("end from a start after now is %v, and want red: %s%s", err, out, errs)
	}
}

// What it costs when this fails: start writes a start end cannot read, or one in another run's file.
func TestBudgetStartWritesTheRunsOwnStart(t *testing.T) {
	t.Parallel()
	tm, out, errs := testTimer(t, Budget{}, "darwin-arm64", false, budgets(t, "darwin-arm64", 100))
	tm.starts = filepath.Join(tm.starts, "budget")
	before := time.Now().Unix()
	if err := tm.run(context.Background(), []string{"release", "start", "42"}); err != nil {
		t.Fatalf("start is %v: %s%s", err, out, errs)
	}
	data, err := os.ReadFile(filepath.Join(tm.starts, "release.42"))
	if err != nil {
		t.Fatal(err)
	}
	start, _, err := readStart("release.42", data)
	if err != nil || start < before || start > time.Now().Unix() {
		t.Errorf("start wrote %q, and want now and a load: %v", data, err)
	}
}

// noBudgetLine is what a step that applied no row prints of why, written out here, not taken from
// the step: on a hosted runner, that it is one; elsewhere, the kind of host.
func noBudgetLine(host string, hosted bool) string {
	if hosted {
		return "no budget on a hosted runner (GITHUB_ACTIONS is set)"
	}
	return "no budget for this kind of host (" + host + ")"
}
