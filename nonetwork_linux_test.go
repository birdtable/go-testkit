//go:build linux

package testkit

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The refusals forceRefusal forces on Linux, beside plain, whose clone flags no clone takes.
const (
	refusalLoopback = "loopback" // an interface there is none of, so the root cannot bring it up
	refusalSameNet  = "samenet"  // a user namespace with no network namespace: a weakened guard
	refusalUpLink   = "uplink"   // an interface up and not loopback beside the namespace's own
	refusalNoLink   = "nolink"   // the tests' link to their network namespace cannot be read
	seamDownTunnel  = "tunnel"   // a tunnel interface that is down, as a host's modules leave one: no refusal
	seamSignals     = "signals"  // each runGuarded says when it passes the run's signals on: no refusal
)

// upLink and downTunnel are the interfaces refusalUpLink and seamDownTunnel add to wayOut's.
const (
	upLink     = "testkit-up0"
	downTunnel = "tunl0"
)

// missingLink is the interface refusalLoopback brings up, which no namespace has.
const missingLink = "testkit-none0"

// missingNetLink is the link refusalNoLink has the tests read, which names no namespace.
const missingNetLink = "/proc/self/ns/testkit-none"

// forceRefusal makes this process's guard fail as refusal says, by the seams of nonetwork_linux.go,
// each of which can only make it fail.
func forceRefusal(refusal string) {
	switch refusal {
	case refusalLoopback:
		loopbackName = missingLink
	case refusalSameNet:
		guardCloneflags = syscall.CLONE_NEWUSER
	case refusalUpLink:
		extraInterfaces = []net.Interface{{Index: 1000, Name: upLink, Flags: net.FlagUp | net.FlagRunning}}
	case refusalNoLink:
		runNetLink = missingNetLink
	case seamDownTunnel:
		extraInterfaces = []net.Interface{{Index: 1000, Name: downTunnel, Flags: 0}}
	case seamSignals:
		signalsPassed = func() { fmt.Println("passing: signals") } //nolint:forbidigo // the child's report, read by the test that started it
	default:
		guardCloneflags = syscall.CLONE_THREAD // a flag no clone takes alone: the system refuses it, as it does a user namespace it will not make
	}
}

// refusalWrap is what a refused run is started under on Linux: nothing, as the seams force it.
func refusalWrap(string) []string { return nil }

// refusalWords are what Main's error says of the refusal.
func refusalWords(refusal string) []string {
	switch refusal {
	case refusalLoopback:
		return []string{"loopback could not be brought up in the new network namespace", missingLink}
	case refusalSameNet:
		return []string{"the new network namespace is the one the run started in"}
	case refusalUpLink:
		return []string{"an interface that is not loopback is up in the guard's network namespace: " + upLink}
	case refusalNoLink:
		return []string{"the network namespace the tests run in cannot be read", missingNetLink}
	}
	return []string{"the system refused the namespace"}
}

// Planted failure: a root that starts the tests with loopback down, or says nothing, makes the run print
// "ran" or Main's error miss the interface. Risk: none past the guard's own.
func TestALoopbackThatWillNotComeUpRefusesTheGuard(t *testing.T) {
	t.Parallel()
	refused(t, refusalLoopback)
}

// Planted failure: a guard whose namespace is the run's own network namespace, as clone flags without
// CLONE_NEWNET give, runs the tests open or nests without end. The seam can only weaken the guard this
// way, and this test holds it to a refusal. Risk: as above.
func TestAGuardLeftInTheRunsNetworkNamespaceRefuses(t *testing.T) {
	t.Parallel()
	refused(t, refusalSameNet)
}

// guardedAddr is the address the guarded run dials on Linux: one of this host's own, which the new
// network namespace does not have, so the guard refuses it and no packet leaves the machine.
func guardedAddr(t *testing.T) string {
	t.Helper()
	return localAddr(t)
}

// guardedHolds checks what the guard holds on Linux beyond the dials: a child given RerunEnv's guard is
// in its parent's network namespace, and did not nest again; and a lookup with Go's resolver fails.
func guardedHolds(t *testing.T, on map[string]string) {
	t.Helper()
	if on["netns"] == "" || on["inner netns"] != on["netns"] {
		t.Errorf("a child given RerunEnv's guard is in network namespace %q, want its parent's %q: it nested again", on["inner netns"], on["netns"])
	}
	lookupFails(t, on)
}

// lookupFails checks that the guarded run's lookup of example.com failed, naming it, with Go's resolver
// in force: GODEBUG's last netdns is go, in the run and in a child of Rerun.
func lookupFails(t *testing.T, on map[string]string) {
	t.Helper()
	if v := on["lookup"]; v == "" || v == "ok" || !strings.Contains(v, "example.com") {
		t.Errorf("under the guard a lookup of example.com gave %q, want it failed naming the name", v)
	}
	for _, k := range []string{"godebug", "inner godebug"} {
		if !strings.HasSuffix(on[k], "netdns=go") {
			t.Errorf("under the guard %s is %q, want it to end netdns=go", k, on[k])
		}
	}
}

// Planted failure: a rerun that drops netdns=go, or puts it before the caller's netdns=cgo, gives the C
// library's resolver, which may reach the host's resolver over a Unix socket and so look the name up;
// one that sets GODEBUG in place of the caller's loses its settings. Risk: a host whose resolver is
// reachable from a namespace with only loopback, which no host's /etc/resolv.conf can name.
func TestOnLinuxAGoLookupUnderNoNetworkFailsAndTheCallersGODEBUGIsKept(t *testing.T) {
	t.Parallel()
	const prior = "netdns=cgo,panicnil=0"
	code, on, stderr := runGuardEnv(t, []string{"GODEBUG=" + prior}, nil, modeOn, guardedAddr(t), plain)
	if _, ran := on["ran"]; code != 0 || !ran {
		t.Fatalf("the guarded run ended %d, ran %v, Main's error %q\n%v\n%s", code, ran, on["main error"], on, stderr)
	}
	lookupFails(t, on)
	if want := prior + ",netdns=go"; on["godebug"] != want {
		t.Errorf("under the guard GODEBUG is %q, want the caller's then netdns=go: %q", on["godebug"], want)
	}
}

// Planted failure: a check that counts an interface that is down as a way out takes the guard's own
// namespace, where a host's modules leave tunl0 and sit0 down, for the run's, and nests without end;
// one that skips the check runs the tests beside a way out. Risk: none past the guard's own.
func TestATunnelInterfaceThatIsDownLetsTheGuardedRunPass(t *testing.T) {
	t.Parallel()
	addr := guardedAddr(t)
	code, on, stderr := runGuard(t, nil, modeOn, addr, seamDownTunnel)
	if _, ran := on["ran"]; code != 0 || !ran {
		t.Fatalf("a guarded run beside a %s that is down ended %d, ran %v, Main's error %q\n%v\n%s", downTunnel, code, ran, on["main error"], on, stderr)
	}
	if v := on["dial"]; v == "ok" || !strings.Contains(v, addr) {
		t.Errorf("beside a %s that is down the guarded dial of %s gave %q, want the guard's error naming it", downTunnel, addr, v)
	}
}

// Planted failure: a run in another network namespace that sees an interface up and not loopback, and
// starts the namespaces again, nests without end or runs beside it; one that says nothing of it leaves
// the interface unnamed. Risk: none past the guard's own.
func TestAnInterfaceUpBesideTheGuardsLoopbackRefusesNamingIt(t *testing.T) {
	t.Parallel()
	refused(t, refusalUpLink)
}

// Planted failure: a refusal that says nothing of the order leaves a uid 0 caller that put contain's
// containment first with "operation not permitted" alone; one that names the order outside contain's
// containment sends a caller in a container under its default seccomp profile, which refuses a new user
// namespace with EPERM, after an option it never passed; one that says either to a caller that is not
// uid 0 misleads those whose host refuses the namespace. Risk: none; the wording is read, and CI runs
// as no uid 0.
func TestAsUID0ARefusedNamespaceSaysToPutNoNetworkFirst(t *testing.T) {
	t.Parallel()
	const order, seccomp = "put NoNetwork before contain.Contain in Main's options", "a container's seccomp profile that refuses a new user namespace"
	denied := &fs.PathError{Op: "fork/exec", Path: "/the/test.binary", Err: syscall.EPERM}
	invalid := &fs.PathError{Op: "fork/exec", Path: "/the/test.binary", Err: syscall.EINVAL}
	for _, tc := range []struct {
		err       error
		uid       int
		contained bool
		says      string
	}{
		{denied, 0, true, order}, {denied, 0, false, seccomp},
		{denied, 1000, true, ""}, {denied, 1000, false, ""}, {invalid, 0, true, ""}, {invalid, 0, false, ""},
	} {
		why := namespaceRefused(tc.err, tc.uid, tc.contained)
		if !strings.Contains(why, "the system refused the namespace: "+tc.err.Error()) {
			t.Errorf("the refusal of %v as uid %d says %q; want the system's error", tc.err, tc.uid, why)
		}
		for _, advice := range []string{order, seccomp} {
			if strings.Contains(why, advice) != (advice == tc.says) {
				t.Errorf("the refusal of %v as uid %d, contained %v, says %q; want %q said: %v", tc.err, tc.uid, tc.contained, why, advice, advice == tc.says)
			}
		}
	}
}

// Planted failure: tests that cannot read which network namespace they run in, and start the
// namespaces again, nest without end; ones that run on unchecked may run beside a way out; a refusal
// that does not name the link leaves the caller to guess. Risk: none past the guard's own.
func TestAnUnreadableNetworkNamespaceLinkRefusesTheGuard(t *testing.T) {
	t.Parallel()
	refused(t, refusalNoLink)
}

// Planted failure: a containedVar that drifts from contain's containVar leaves a uid 0 caller that put
// contain first told of a seccomp profile, and the order unsaid; one, or a containedMounts, that drifts
// has Shards split a ContainMounts run, whose tests that mount then skip. Risk: none; a file of the
// repository is read.
func TestTheContainMarkerNoNetworkReadsIsContainsOwn(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("contain/contain.go")
	if err != nil {
		t.Fatal(err)
	}
	if want := "const containVar = " + strconv.Quote(containedVar) + "\n"; !strings.Contains(string(b), want) {
		t.Errorf("contain/contain.go does not hold %q: NoNetwork's containedVar is not contain's marker", want)
	}
	word, _ := strings.CutSuffix(containedMounts, ":")
	if want := "\tpartMounts = " + strconv.Quote(word) + " "; !strings.Contains(string(b), want) {
		t.Errorf("contain/contain.go does not hold %q: Shards' containedMounts is not contain's word", want)
	}
}

// Planted failure: a runGuarded whose goroutine that passes the run's signals on still waits on its
// channel after it returns, as one that ranges over a channel signal.Stop never closes does, leaves it
// in the first run and in the namespace's root, so NoLeaks after Main ends the run 1 naming it, as a
// consumer's leak check fails every package under NoNetwork. Risk: none past the guard's own.
func TestOnLinuxAGuardedRunLeavesNoGoroutineForALeakCheck(t *testing.T) {
	t.Parallel()
	code, on, stderr := runGuard(t, nil, modeLeak, guardedAddr(t), plain)
	if _, ran := on["ran"]; code != 0 || !ran {
		t.Fatalf("a guarded run with NoLeaks after Main ended %d, ran %v, Main's error %q, want 0 and the run ran\n%s", code, ran, on["main error"], stderr)
	}
}

// Planted failure: a runGuarded that ends the goroutine passing the signals on before the tests end,
// or never starts it, leaves a SIGTERM to the first run with no one to pass it to the tests, which
// then never end 7 and say so. Risk: none past the guard's own; the SIGTERM goes only once both
// runGuarded say they pass signals on (seamSignals) and the tests' run says it is ready.
func TestOnLinuxASignalDuringAGuardedRunReachesTheTests(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), Scale(t, time.Minute, 4, 0))
	defer cancel()
	cmd := exec.CommandContext(ctx, self, guardWord, modeSignal, guardedAddr(t), seamSignals) //nolint:gosec // this test binary
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	passing, ready, sent := 0, false, false
	var lines []string
	for sc := bufio.NewScanner(out); sc.Scan(); {
		lines = append(lines, sc.Text())
		switch sc.Text() {
		case "passing: signals":
			passing++
		case "ready":
			ready = true
		}
		if !sent && passing == 2 && ready {
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			sent = true
		}
	}
	if err := cmd.Wait(); err != nil {
		if _, ok := err.(*exec.ExitError); !ok { //nolint:errorlint // Wait's own error type, never wrapped
			t.Fatalf("the guarded run could not be waited for: %v", err)
		}
	}
	if code := cmd.ProcessState.ExitCode(); !sent || code != 7 || !slices.Contains(lines, "signal: terminated") {
		t.Fatalf("a guarded run sent a SIGTERM (%v) ended %d and said %q, want 7 and the tests naming the signal\n%s", sent, code, lines, stderr.String())
	}
}

// idsReport is modeIDs's run: the ids the tests run as, the maps of their user namespace and of their
// parent's, the namespace's root, the capability sets of each, and what a check of trust that reads
// /proc/self/uid_map as go-files' trust package does makes of a folder the tests make.
func idsReport() int {
	root := strconv.Itoa(os.Getppid())
	fmt.Println("ran")               //nolint:forbidigo // the child's report, read by the test that started it
	fmt.Println("uid:", os.Getuid()) //nolint:forbidigo // as above
	fmt.Println("gid:", os.Getgid()) //nolint:forbidigo // as above
	for _, f := range []string{"uid_map", "gid_map"} {
		fmt.Printf("%s: %s\n", f, mapLine("/proc/self/"+f))          //nolint:forbidigo // as above
		fmt.Printf("root %s: %s\n", f, mapLine("/proc/"+root+"/"+f)) //nolint:forbidigo // as above
	}
	for who, path := range map[string]string{"": "/proc/self/status", "root ": "/proc/" + root + "/status"} {
		b, err := os.ReadFile(path)
		if err != nil {
			fmt.Printf("%sstatus: %v\n", who, err) //nolint:forbidigo // as above
			continue
		}
		for line := range strings.Lines(string(b)) {
			if k, v, ok := strings.Cut(line, ":"); ok && strings.HasPrefix(k, "Cap") {
				fmt.Printf("%s%s: %s\n", who, k, strings.TrimSpace(v)) //nolint:forbidigo // as above
			}
		}
	}
	netns, _ := os.Readlink(netLink)    // empty where it cannot be read, which the test refuses
	fmt.Println("netns:", netns)        //nolint:forbidigo // as above
	fmt.Println("trust:", trustsHere()) //nolint:forbidigo // as above
	return 0
}

// mapLine is the id map at path as one line of its fields, or why it could not be read.
func mapLine(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return err.Error()
	}
	return strings.Join(strings.Fields(string(b)), " ")
}

// trustsHere is "ok" where a check of trust as go-files' trust package makes it (its noRoot, trust.go
// at go-files 261979c, lines 726-735) would trust a folder this process makes, and otherwise why not:
// every line of /proc/self/uid_map is three numbers, none maps id 0 inside or outside, none covers the
// kernel's overflow id, and the folder is this account's.
func trustsHere() string {
	b, err := os.ReadFile("/proc/sys/kernel/overflowuid")
	if err != nil {
		return err.Error()
	}
	var o uint32
	if _, err := fmt.Sscan(string(b), &o); err != nil {
		return "the overflow id: " + err.Error()
	}
	m, err := os.ReadFile("/proc/self/uid_map")
	if err != nil {
		return err.Error()
	}
	for l := range strings.Lines(strings.TrimSpace(string(m))) {
		var in, out, n uint32
		if _, err := fmt.Sscanf(l, "%d %d %d", &in, &out, &n); err != nil || in == 0 || out == 0 || in <= o && o-in < n {
			return fmt.Sprintf("/proc/self/uid_map line %q maps root, host root or the overflow account", strings.TrimSpace(l))
		}
	}
	dir, err := os.MkdirTemp("", "testkit-trust-")
	if err != nil {
		return err.Error()
	}
	defer func() { _ = os.RemoveAll(dir) }() // a folder the report made, in the run's own temp folder
	var st syscall.Stat_t
	if err := syscall.Stat(dir, &st); err != nil {
		return err.Error()
	}
	if me := os.Getuid(); int(st.Uid) != me { //nolint:forbidigo // arch.ports.24: Linux's test of the guard's map reads the ids it maps
		return fmt.Sprintf("the folder made is owned by uid %d, not this account's %d", st.Uid, me)
	}
	return "ok"
}

// Planted failure: a guard that maps the caller as root in either of its user namespaces, as {0, uid}
// for the root's or {uid, 0} for the tests' (go-testkit v0.14.0 and before), gives the tests a uid_map
// with id 0 on one side, which a check of trust such as go-files' reads as root's, so a data folder made
// inside NoNetwork is refused; a root given more than CAP_NET_ADMIN, or tests given any capability, as
// an ambient set carried past their namespace's start would, shows in the sets. Risk: a kernel that
// will not raise an ambient capability in a new user namespace refuses the guard, as it refuses contain.
func TestOnLinuxTheGuardedTestsAreMappedAsThemselvesAndHoldNoCapability(t *testing.T) {
	t.Parallel()
	code, on, stderr := runGuard(t, nil, modeIDs, guardedAddr(t), plain)
	if _, ran := on["ran"]; code != 0 || !ran {
		t.Fatalf("the guarded run ended %d, ran %v, Main's error %q\n%v\n%s", code, ran, on["main error"], on, stderr)
	}
	outer, err := os.Readlink(netLink)
	if err != nil {
		t.Fatal(err)
	}
	if on["netns"] == "" || on["netns"] == outer {
		t.Fatalf("the guarded run's network namespace is %q, want one other than this test's %q", on["netns"], outer)
	}
	uid, gid := os.Getuid(), os.Getgid() //nolint:forbidigo // arch.ports.24: as in trustsHere
	if on["uid"] != strconv.Itoa(uid) || on["gid"] != strconv.Itoa(gid) {
		t.Errorf("the guarded tests run as uid %s, gid %s; want the caller's, %d and %d", on["uid"], on["gid"], uid, gid)
	}
	for k, id := range map[string]int{"uid_map": uid, "gid_map": gid, "root uid_map": uid, "root gid_map": gid} {
		if want := fmt.Sprintf("%d %d 1", id, id); on[k] != want {
			t.Errorf("the guarded tests read %s %q, want %q: the caller mapped as itself", k, on[k], want)
		}
	}
	if uid == 0 {
		// Host root is root inside too, which a check of trust rightly reads as root's.
		if on["trust"] == "ok" {
			t.Errorf("as uid 0 a check of trust inside the guard passed; want it to read root's map and refuse")
		}
		return
	}
	if on["trust"] != "ok" {
		t.Errorf("a check of trust as go-files makes it refused a folder made inside the guard: %s", on["trust"])
	}
	// The root holds CAP_NET_ADMIN in each of its sets, inheritable too: an ambient capability must be
	// permitted and inheritable both. A new user namespace empties the inheritable and ambient sets of
	// the tests' namespace, so they hold none.
	netAdmin := uint64(1) << capNetAdmin
	for _, k := range []string{"CapInh", "CapPrm", "CapEff", "CapAmb", "root CapInh", "root CapPrm", "root CapEff", "root CapAmb"} {
		want := uint64(0)
		if strings.HasPrefix(k, "root ") {
			want = netAdmin
		}
		var got uint64
		if _, err := fmt.Sscanf(on[k], "%x", &got); err != nil || got != want {
			t.Errorf("under the guard %s is %q, want %#x", k, on[k], want)
		}
	}
}

// Planted failure: a guardRoot that takes any process whose environment names the root's part for the
// root, as one that no longer reads uid 0 would, ends a run that a stray variable reached, or starts the
// tests from a process that cannot bring loopback up. Only ids that are the caller's, with CAP_NET_ADMIN
// held, make the root. rootIDs is that decision alone, read before guardRoot touches fd 3, so the
// refusal of each row is the ids' or the capability's and never the pipe's. Risk: none.
func TestOnlyTheCallersIDsHoldingNetAdminAreTheGuardsRoot(t *testing.T) {
	t.Parallel()
	const uid, gid = 1001, 1002
	for _, c := range []struct {
		arg      string
		netAdmin bool
		want     bool
	}{
		{"1001:1002:net:[1]", true, true},
		{"1001:1002:net:[1]", false, false},
		{"1002:1002:net:[1]", true, false},
		{"1001:1001:net:[1]", true, false},
		{"0:1002:net:[1]", true, false},
		{"1001:0:net:[1]", true, false},
		{"x:1002:net:[1]", true, false},
		{"1001:1002", true, false},
	} {
		if got := rootIDs(c.arg, uid, gid, c.netAdmin); got != c.want {
			t.Errorf("rootIDs(%q, %d, %d, CAP_NET_ADMIN %v) = %v, want %v", c.arg, uid, gid, c.netAdmin, got, c.want)
		}
	}
	if os.Getuid() != 0 && holdsNetAdmin() { //nolint:forbidigo // arch.ports.24: as in trustsHere
		t.Errorf("this test, outside any guard and not uid 0, reads CAP_NET_ADMIN as held")
	}
}
