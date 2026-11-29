package testkit

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// offTarget is the address the rows dial off the machine: TEST-NET-1, which no network routes, so
// a guard that let it through sends one SYN to a documentation address.
const offTarget = "192.0.2.1:9"

// guardTB is a testing.TB for a test Dials holds: it keeps each failure, and runs its cleanups when
// end is called, so a row reads what Dials said of the test. Setenv and the rest are t's.
type guardTB struct {
	testing.TB
	failed   []string
	cleanups []func()
}

func (g *guardTB) Helper() {}
func (g *guardTB) Errorf(format string, args ...any) {
	g.failed = append(g.failed, fmt.Sprintf(format, args...))
}
func (g *guardTB) Fatalf(format string, args ...any) { g.Errorf(format, args...); runtime.Goexit() }
func (g *guardTB) Cleanup(f func())                  { g.cleanups = append(g.cleanups, f) }

// end runs the cleanups, the last first, as a test's end does.
func (g *guardTB) end() {
	for _, f := range slices.Backward(g.cleanups) {
		f()
	}
	g.cleanups = nil
}

// ownRun gives the rest of t a Main run tally of its own, so the dials t has Dials refuse on purpose
// fail neither this package's run nor another test's, and is that tally. t is serial, as Dials is.
func ownRun(t *testing.T) *refusals {
	t.Helper()
	tally := &refusals{}
	outer := runRefused.Swap(tally)
	t.Cleanup(func() { runRefused.Store(outer) })
	return tally
}

// guarded runs f with a guardTB of t on a goroutine of its own, which a fatal failure ends, then
// ends the guardTB and returns what it failed with.
func guarded(t *testing.T, f func(*guardTB)) []string {
	t.Helper()
	g := &guardTB{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		f(g)
	}()
	<-done
	g.end()
	return g.failed
}

// get fetches url with client and is its body, failing t on any error.
func get(t *testing.T, client *http.Client, url string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("a get of %s through the guard: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// server is an httptest server on loopback that answers "here", closed at t's end.
func server(t *testing.T) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "here") }))
	t.Cleanup(s.Close)
	return s
}

// TestADialOffTheMachineIsRefusedAndFailsTheTestNamingIt: a dial through Dials to an address off the
// machine is refused with an error that names it, and the test fails at its end naming the address,
// though the code dropped the error.
//
// What it costs when this fails: a test whose code swallows a refused dial passes, and the code goes
// out to the network in production where the test said it would not.
func TestADialOffTheMachineIsRefusedAndFailsTheTestNamingIt(t *testing.T) { //nolint:paralleltest // serial: Dials holds http.DefaultTransport and calls t.Setenv.
	tally := ownRun(t)
	var err error
	failed := guarded(t, func(g *guardTB) {
		_, err = Dials(g).DialContext(t.Context(), "tcp", offTarget)
	})
	if err == nil || !strings.Contains(err.Error(), offTarget) {
		t.Errorf("the dial to %s gave %v; want it refused, naming the address", offTarget, err)
	}
	if len(failed) != 1 || !strings.Contains(failed[0], "tcp "+offTarget) {
		t.Errorf("the test failed with %q; want one failure naming tcp %s", failed, offTarget)
	}
	if got := tally.all(); len(got) != 1 || got[0] != "tcp "+offTarget {
		t.Errorf("the run's tally holds %q; want tcp %s", got, offTarget)
	}
}

// TestALoopbackServerWorksThroughDialsAndIsCounted: an httptest server answers a client that dials
// through Dials, the dial is counted, and the test does not fail.
//
// What it costs when this fails: a test that talks to its own loopback server cannot use the guard.
func TestALoopbackServerWorksThroughDialsAndIsCounted(t *testing.T) { //nolint:paralleltest // serial: Dials holds http.DefaultTransport and calls t.Setenv.
	s := server(t)
	var body string
	var count int
	failed := guarded(t, func(g *guardTB) {
		d := Dials(g)
		client := &http.Client{Transport: &http.Transport{DialContext: d.DialContext}}
		defer client.CloseIdleConnections()
		body = get(t, client, s.URL)
		count = d.Loopback()
	})
	if body != "here" || count != 1 || len(failed) != 0 {
		t.Errorf("the loopback server answered %q over %d dials counted, and the test failed with %q; want here, 1 and none", body, count, failed)
	}
}

// TestLocalhostByNameIsLoopbackToDials: a dial to localhost by name reaches a listener on
// 127.0.0.1 and is counted, and the test does not fail.
//
// What it costs when this fails: code that dials localhost, as a config often names it, fails under
// the guard.
func TestLocalhostByNameIsLoopbackToDials(t *testing.T) { //nolint:paralleltest // serial: Dials holds http.DefaultTransport and calls t.Setenv.
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	_, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	var count int
	failed := guarded(t, func(g *guardTB) {
		d := Dials(g)
		c, err := d.DialContext(t.Context(), "tcp", net.JoinHostPort("localhost", port))
		if err != nil {
			t.Errorf("the dial to localhost:%s: %v", port, err)
			return
		}
		_ = c.Close()
		count = d.Loopback()
	})
	if count != 1 || len(failed) != 0 {
		t.Errorf("localhost was counted %d times, and the test failed with %q; want 1 and none", count, failed)
	}
}

// TestDialsLetsThroughLoopbackAloneWithoutALookup: what Dials lets through is tcp or udp, a port that
// is a number, and a loopback address or localhost, which it dials as 127.0.0.1 and ::1 as the
// network allows; every other network, port or host is refused, a name without a lookup.
//
// What it costs when this fails: a dial over a Unix socket, to the unspecified address or to a name
// that resolves off the machine, or the lookup of that name, gets past the guard.
func TestDialsLetsThroughLoopbackAloneWithoutALookup(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		network, address string
		want             string // the addresses dialed, or "" for a refusal
	}{
		{"tcp", "127.0.0.1:80", "127.0.0.1:80"},
		{"udp4", "127.1.2.3:53", "127.1.2.3:53"},
		{"tcp6", "[::1]:80", "[::1]:80"},
		{"tcp", "localhost:80", "127.0.0.1:80 [::1]:80"},
		{"tcp4", "localhost:80", "127.0.0.1:80"},
		{"udp6", "localhost:80", "[::1]:80"},
		{"tcp", offTarget, ""},
		{"tcp", "0.0.0.0:80", ""},
		{"tcp", "[::]:80", ""},
		{"tcp", "example.com:80", ""},
		{"tcp", "localhost.:80", ""},
		{"tcp", "a.localhost:80", ""},
		{"tcp", "127.0.0.1:http", ""},
		{"tcp", "127.0.0.1", ""},
		{"unix", "/tmp/s", ""},
		{"ip4:icmp", "127.0.0.1", ""},
		{"ip4:tcp", "127.0.0.1:80", ""},
		{"unix", "127.0.0.1:80", ""},
	} {
		got, err := loopbackOf(row.network, row.address)
		if row.want == "" {
			if err == nil || !strings.Contains(err.Error(), row.address) {
				t.Errorf("%s %s gave %v, %v; want it refused, naming it", row.network, row.address, got, err)
			}
			continue
		}
		if err != nil || strings.Join(got, " ") != row.want {
			t.Errorf("%s %s gave %v, %v; want %s", row.network, row.address, got, err, row.want)
		}
	}
}

// TestTheDefaultTransportIsHeldAndALaterTestGetsItBack: under Dials, http.DefaultClient is refused
// off the machine and reaches a loopback server, counted; at the test's end the transport it found
// is back, so a later test dials as before.
//
// What it costs when this fails: http.Get goes out past the guard, or every test after the guarded
// one dials through a guard whose test has ended.
func TestTheDefaultTransportIsHeldAndALaterTestGetsItBack(t *testing.T) { //nolint:paralleltest // serial: Dials holds http.DefaultTransport and calls t.Setenv.
	s := server(t)
	found := http.DefaultTransport
	t.Run("held", func(t *testing.T) { //nolint:paralleltest // serial: Dials holds http.DefaultTransport.
		d := Dials(t)
		if http.DefaultTransport == found {
			t.Fatal("http.DefaultTransport is the one found; want it held")
		}
		if body := get(t, http.DefaultClient, s.URL); body != "here" || d.Loopback() != 1 {
			t.Errorf("the loopback server answered %q over %d dials counted; want here and 1", body, d.Loopback())
		}
	})
	t.Run("later", func(t *testing.T) { //nolint:paralleltest // serial: it reads http.DefaultTransport after held.
		if http.DefaultTransport != found {
			t.Errorf("http.DefaultTransport is %T %p after the guarded test; want the one found, %p", http.DefaultTransport, http.DefaultTransport, found)
		}
	})
	ownRun(t)
	var err error
	failed := guarded(t, func(g *guardTB) {
		Dials(g)
		resp, gerr := http.Get("http://" + offTarget + "/") //nolint:noctx // http.Get is the call the guard holds
		if gerr == nil {
			_ = resp.Body.Close()
		}
		err = gerr
	})
	if err == nil || !strings.Contains(err.Error(), offTarget) || len(failed) != 1 || !strings.Contains(failed[0], offTarget) {
		t.Errorf("http.Get of %s under the guard gave %v, and the test failed with %q; want it refused and the test failed, each naming the address", offTarget, err, failed)
	}
}

// TestADefaultClientDialAfterTheTestEndedGoesPastDials: what Dials cannot see, as its doc says. A
// goroutine of a test that Dials held, which waits for the test's end and then calls http.Get,
// which goes through http.DefaultClient, dials through the transport the end put back, not the
// guard: the dial is made, Dials counts none, and Main's run passes. The request goes to a loopback
// server, so the row sends nothing off the machine; one to any other address goes the same way,
// unrefused.
//
// What it costs when this fails: nothing is lost, but the doc and the README promise less than
// Dials does, and the cannot-see lists name a case that is held.
func TestADefaultClientDialAfterTheTestEndedGoesPastDials(t *testing.T) { //nolint:paralleltest // serial: run clears the process's environment, and Dials holds http.DefaultTransport.
	s := server(t)
	var d *DialGuard
	var body string
	var gerr error
	ended := make(chan struct{})
	done := make(chan struct{})
	code, err := run(runner(func() int {
		guarded(t, func(g *guardTB) {
			d = Dials(g)
			go func() { // leaked past the test, as the code under test leaves it
				defer close(done)
				<-ended
				resp, err := http.Get(s.URL) //nolint:noctx // http.Get is the call the guard held during the test
				if gerr = err; err == nil {
					defer func() { _ = resp.Body.Close() }()
					b, rerr := io.ReadAll(resp.Body)
					body, gerr = string(b), rerr
				}
			}()
		})
		close(ended)
		<-done
		return 0
	}), os.Environ(), nil)
	http.DefaultClient.CloseIdleConnections()
	if body != "here" || gerr != nil || d.Loopback() != 0 || code != 0 || err != nil {
		t.Errorf("http.Get after the test ended got %q, %v with %d dials counted, and the run gave %d, %v; want here, 0 counted, 0 and no error", body, gerr, d.Loopback(), code, err)
	}
}

// TestASecondDialsWhileOneHoldsTheTransportFailsTheTest: a second Dials while one holds the
// transport fails the test, and the first's end still puts back the transport it found.
//
// What it costs when this fails: the second guard takes the first's transport as the one found, and
// the run ends with a guard in http.DefaultTransport.
func TestASecondDialsWhileOneHoldsTheTransportFailsTheTest(t *testing.T) { //nolint:paralleltest // serial: Dials holds http.DefaultTransport and calls t.Setenv.
	found := http.DefaultTransport
	failed := guarded(t, func(g *guardTB) {
		Dials(g)
		Dials(g)
	})
	if len(failed) != 1 || !strings.Contains(failed[0], "another Dials holds http.DefaultTransport") {
		t.Errorf("a second Dials failed the test with %q; want it to say another Dials holds the transport", failed)
	}
	if http.DefaultTransport != found {
		t.Errorf("http.DefaultTransport is %p after both ended; want the one found, %p", http.DefaultTransport, found)
	}
}

// TestDialsInAParallelTestPanics: Dials in a parallel test panics, as t.Setenv does, and holds
// nothing.
//
// What it costs when this fails: two parallel tests swap http.DefaultTransport under each other, and
// one test's dials fail another.
func TestDialsInAParallelTestPanics(t *testing.T) {
	t.Parallel()
	found := http.DefaultTransport
	defer func() {
		if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "Setenv") {
			t.Errorf("Dials in a parallel test gave %v; want t.Setenv's panic", r)
		}
		if transportHolder.Load() != nil || http.DefaultTransport != found {
			t.Error("Dials in a parallel test holds the transport")
		}
	}()
	Dials(t)
}

// TestADialRefusedByDialsFailsMainsRun: a run whose test swallowed a refused dial, and one whose
// goroutine dialed off the machine after its test ended, fail Main with a code of 1 and an error
// naming each dial; the test fails once, and a run that dialed loopback alone passes.
//
// What it costs when this fails: a run goes green though its code reached for the network, as the
// dial came after the test that made it had ended.
func TestADialRefusedByDialsFailsMainsRun(t *testing.T) { //nolint:paralleltest // serial: run clears the process's environment, and Dials holds http.DefaultTransport.
	s := server(t)
	var failed []string
	code, err := run(runner(func() int {
		var d *DialGuard
		failed = guarded(t, func(g *guardTB) {
			d = Dials(g)
			_, _ = d.DialContext(t.Context(), "tcp", offTarget) // the code under test drops the error
		})
		_, _ = d.DialContext(t.Context(), "udp", "192.0.2.2:53") // after the test's end
		return 0
	}), os.Environ(), nil)
	if code != 1 || err == nil || !strings.Contains(err.Error(), "tcp "+offTarget) || !strings.Contains(err.Error(), "udp 192.0.2.2:53") {
		t.Errorf("the run gave %d, %v; want 1 and an error naming both dials", code, err)
	}
	if len(failed) != 1 || strings.Contains(failed[0], "192.0.2.2") {
		t.Errorf("the test failed with %q; want it failed once, for the dial it made while it ran", failed)
	}
	code, err = run(runner(func() int {
		guarded(t, func(g *guardTB) {
			client := &http.Client{Transport: &http.Transport{DialContext: Dials(g).DialContext}}
			defer client.CloseIdleConnections()
			get(t, client, s.URL)
		})
		return 0
	}), os.Environ(), nil)
	if code != 0 || err != nil {
		t.Errorf("a run that dialed loopback alone gave %d, %v; want 0 and no error", code, err)
	}
}

// TestTheHeldTransportDialsThroughTheGuardWithNoProxy: the transport Dials puts in
// http.DefaultTransport has no proxy and no dial of its own but the guard's, whether the transport
// it found was an *http.Transport with a proxy and dials of its own or some other RoundTripper.
//
// What it costs when this fails: a request goes to a proxy on loopback, which the guard lets
// through, and the proxy carries it off the machine; or a dial of the found transport's goes past
// the guard.
func TestTheHeldTransportDialsThroughTheGuardWithNoProxy(t *testing.T) {
	t.Parallel()
	proxy, err := url.Parse("http://127.0.0.1:3128")
	if err != nil {
		t.Fatal(err)
	}
	var d net.Dialer
	g := &DialGuard{}
	for _, found := range []http.RoundTripper{
		&http.Transport{Proxy: http.ProxyURL(proxy), DialContext: d.DialContext, DialTLSContext: d.DialContext},
		roundTripper(func(*http.Request) (*http.Response, error) { return nil, nil }),
	} {
		tr := g.transport(found)
		if tr.Proxy != nil || tr.DialTLSContext != nil || tr.DialContext == nil {
			t.Errorf("the transport held for a %T has a proxy %t, a TLS dial of its own %t and a dial %t; want no proxy, no TLS dial and the guard's", found, tr.Proxy != nil, tr.DialTLSContext != nil, tr.DialContext != nil)
			continue
		}
		if _, err := tr.DialContext(t.Context(), "tcp", offTarget); err == nil || !strings.Contains(err.Error(), "Dials refused") {
			t.Errorf("the transport held for a %T dialed %s with %v; want the guard's refusal", found, offTarget, err)
		}
	}
}

// roundTripper is an http.RoundTripper that is not an *http.Transport.
type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
