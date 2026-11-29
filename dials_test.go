package testkit

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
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
	"sync/atomic"
	"testing"
	"time"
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
// off the machine and reaches a loopback server, counted, through the transport found, held in place;
// at the test's end that transport is let go, so a later test dials as before.
//
// What it costs when this fails: http.Get goes out past the guard, or every test after the guarded
// one dials through a guard whose test has ended.
func TestTheDefaultTransportIsHeldAndALaterTestGetsItBack(t *testing.T) { //nolint:paralleltest // serial: Dials holds http.DefaultTransport and calls t.Setenv.
	s := server(t)
	found := http.DefaultTransport
	t.Run("held", func(t *testing.T) { //nolint:paralleltest // serial: Dials holds http.DefaultTransport.
		d := Dials(t)
		if http.DefaultTransport != found {
			t.Fatalf("http.DefaultTransport is %T %p under Dials; want the one found, %p, held in place", http.DefaultTransport, http.DefaultTransport, found)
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
// which goes through http.DefaultClient, dials through the transport's own dial, not the guard: the
// field Dials wrote stays, and forwards to that once no Dials holds the transport. The dial is made,
// Dials counts none, and Main's run passes. The request goes to a loopback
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
// transport fails the test, and http.DefaultTransport is the transport found after both ended.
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

// pointerTripper is an http.RoundTripper that is not an *http.Transport, and compares as a pointer.
type pointerTripper struct{ _ int }

func (*pointerTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("pointerTripper makes no request")
}

// TestAClientThatTookTheDefaultTransportBeforeDialsIsHeld: a client, and a RoundTripper built around
// the transport, that took http.DefaultTransport before Dials, as a package-level client or one built
// at init or in TestMain does, dial through the guard: a request off the machine is refused and fails
// the test naming the address, and one to a loopback server is counted. At the test's end
// http.DefaultTransport is the transport found.
//
// What it costs when this fails: a client built before the test dials off the machine unseen, and
// the test passes while its code reaches the network.
func TestAClientThatTookTheDefaultTransportBeforeDialsIsHeld(t *testing.T) { //nolint:paralleltest // serial: Dials holds http.DefaultTransport and calls t.Setenv.
	s := server(t)
	found := http.DefaultTransport
	early := &http.Client{Transport: found}
	wrapped := &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) { return found.RoundTrip(r) })}
	ownRun(t)
	var d *DialGuard
	var offErr error
	var body string
	failed := guarded(t, func(g *guardTB) {
		d = Dials(g)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+offTarget+"/", nil)
		if err != nil {
			t.Error(err)
			return
		}
		resp, err := early.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		offErr = err
		body = get(t, wrapped, s.URL)
	})
	early.CloseIdleConnections()
	if offErr == nil || !strings.Contains(offErr.Error(), offTarget) || len(failed) != 1 || !strings.Contains(failed[0], offTarget) {
		t.Errorf("a client built before Dials got %v off the machine, and the test failed with %q; want it refused and the test failed, each naming the address", offErr, failed)
	}
	if body != "here" || d.Loopback() != 1 {
		t.Errorf("a RoundTripper built around the transport before Dials got %q over %d dials counted; want here and 1", body, d.Loopback())
	}
	if http.DefaultTransport != found {
		t.Errorf("http.DefaultTransport is %p after the test; want the one found, %p", http.DefaultTransport, found)
	}
}

// TestTheTransportDialsAndProxiesThroughItsOwnAgainAfterTheTest: an *http.Transport in
// http.DefaultTransport with a proxy and a dial of its own gives no proxy and dials through the guard
// while Dials holds it, and gives its own proxy and dials through its own dial again at the test's
// end, the next Dials's too; one with the deprecated Dial alone, and one with no dial, are held the
// same, and dial as they did after.
//
// What it costs when this fails: a request under Dials goes to a proxy on loopback, which the guard
// lets through, and the proxy carries it off the machine; or every test after a guarded one dials
// through a guard, or a proxy, that is not its own.
func TestTheTransportDialsAndProxiesThroughItsOwnAgainAfterTheTest(t *testing.T) { //nolint:paralleltest // serial: it sets http.DefaultTransport, and Dials holds it.
	s := server(t)
	proxy, err := url.Parse("http://127.0.0.1:3128")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://example.com/", nil)
	errOwn := errors.New("the transport's own dial")
	var own atomic.Int32
	ownDial := func(context.Context, string, string) (net.Conn, error) { own.Add(1); return nil, errOwn }
	for _, row := range []struct { //nolint:paralleltest // serial: each row sets http.DefaultTransport.
		name string
		tr   *http.Transport
		want func(error) bool
	}{
		{"a proxy and a DialContext", &http.Transport{Proxy: http.ProxyURL(proxy), DialContext: ownDial}, func(err error) bool { return errors.Is(err, errOwn) }},
		{"the deprecated Dial", &http.Transport{Dial: func(n, a string) (net.Conn, error) { return ownDial(t.Context(), n, a) }}, func(err error) bool { return errors.Is(err, errOwn) }}, //nolint:staticcheck // the deprecated Dial is the field this row holds
		{"no dial", &http.Transport{}, func(err error) bool { return err == nil }},
	} {
		t.Run(row.name, func(t *testing.T) {
			found := http.DefaultTransport
			http.DefaultTransport = row.tr
			t.Cleanup(func() { http.DefaultTransport = found })
			ownRun(t)
			for range 2 {
				own.Store(0)
				failed := guarded(t, func(g *guardTB) {
					Dials(g)
					if http.DefaultTransport != row.tr {
						t.Errorf("http.DefaultTransport is %p under Dials; want the transport found, %p, held in place", http.DefaultTransport, row.tr)
					}
					if row.tr.Proxy != nil {
						if u, err := row.tr.Proxy(req); u != nil || err != nil {
							t.Errorf("the held transport's proxy is %v, %v; want none", u, err)
						}
					}
					if row.tr.DialContext == nil {
						t.Error("the held transport has no DialContext; want the guard's")
					} else if _, err := row.tr.DialContext(t.Context(), "tcp", offTarget); err == nil || !strings.Contains(err.Error(), "Dials refused") {
						t.Errorf("the held transport dialed %s with %v; want the guard's refusal", offTarget, err)
					}
				})
				if len(failed) != 1 || own.Load() != 0 {
					t.Errorf("the test failed with %q, and the transport's own dial ran %d times; want one failure and 0", failed, own.Load())
				}
				if row.tr.Proxy != nil {
					if u, err := row.tr.Proxy(req); u == nil || u.String() != proxy.String() || err != nil {
						t.Errorf("the transport's proxy after the test is %v, %v; want its own, %s", u, err, proxy)
					}
				}
				if row.tr.DialContext == nil {
					t.Error("the transport has no DialContext after the test; want the one Dials wrote, forwarding to its own")
					continue
				}
				c, err := row.tr.DialContext(t.Context(), "tcp", s.Listener.Addr().String())
				if c != nil {
					_ = c.Close()
				}
				if !row.want(err) {
					t.Errorf("the transport dialed after the test with %v; want what its own dial gives", err)
				}
			}
		})
	}
}

// TestATransportDialsCannotHoldInPlaceIsCopiedForTheTest: where http.DefaultTransport is
// not an *http.Transport, or dials TLS through a function of its own, Dials puts a copy that dials
// through the guard in the variable for the test's time, and the one found back at its end.
//
// What it costs when this fails: http.Get goes out past the guard through a TLS dial of the
// transport's own, or every later test dials through a guard whose test has ended.
func TestATransportDialsCannotHoldInPlaceIsCopiedForTheTest(t *testing.T) { //nolint:paralleltest // serial: it sets http.DefaultTransport, and Dials holds it.
	var d net.Dialer
	for _, tr := range []http.RoundTripper{
		&http.Transport{DialTLSContext: d.DialContext},
		&pointerTripper{},
	} {
		found := http.DefaultTransport
		http.DefaultTransport = tr
		var held http.RoundTripper
		guarded(t, func(g *guardTB) {
			Dials(g)
			held = http.DefaultTransport
		})
		after := http.DefaultTransport
		http.DefaultTransport = found
		if h, ok := held.(*http.Transport); !ok || h == tr || h.DialTLSContext != nil || h.DialContext == nil {
			t.Errorf("for a %T, Dials put %T in the variable; want a copy of its own with no TLS dial and the guard's", tr, held)
		}
		if after != tr {
			t.Errorf("for a %T, http.DefaultTransport after the test is %T; want the one found", tr, after)
		}
	}
}

// h2Server is an httptest TLS server on loopback with HTTP/2 on, closed at t's end, and a pool that
// trusts its certificate.
func h2Server(t *testing.T) (*httptest.Server, *x509.CertPool) {
	t.Helper()
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	s.EnableHTTP2 = true
	s.StartTLS()
	t.Cleanup(s.Close)
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	return s, roots
}

// protoOf is the protocol of a get of url through http.DefaultClient, or the error's text.
func protoOf(t *testing.T, url string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		return err.Error()
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err.Error()
	}
	_ = resp.Body.Close()
	return resp.Proto
}

// inDefault puts tr in http.DefaultTransport for the rest of t, with a Main run tally of its own.
func inDefault(t *testing.T, tr http.RoundTripper) {
	t.Helper()
	found := http.DefaultTransport
	http.DefaultTransport = tr
	t.Cleanup(func() { http.DefaultTransport = found })
	ownRun(t)
}

// withOnceField has chose read field for the rest of t, so the field "nowhere" runs its fallback.
func withOnceField(t *testing.T, field string) {
	t.Helper()
	was := onceField
	onceField = field
	t.Cleanup(func() { onceField = was })
}

// TestDialsFindsTheTransportsOnce: chose finds net/http's once in an http.Transport on the Go the
// tests run on: false on a transport that has not chosen its protocols, true once
// CloseIdleConnections has had it choose. When a new Go fails this row, that is a ticket, not a
// skip. The planted red: chose reading a field net/http lacks, and it says true on the fresh one.
//
// What it costs when this fails: Dials has every transport choose at the run's first Dials, as on
// that Go its doc says, so a TLS config or GODEBUG set after it on the stock transport is not
// chosen for.
func TestDialsFindsTheTransportsOnce(t *testing.T) {
	t.Parallel()
	tr := &http.Transport{ForceAttemptHTTP2: true}
	before := chose(tr)
	tr.CloseIdleConnections()
	if before || !chose(tr) {
		t.Errorf("chose said %v before the transport chose and %v after; want false, then true", before, chose(tr))
	}
}

// TestAStockTransportChoosesAtItsFirstRequestUnderDialsAsWithNone: a transport with the stock
// http.DefaultTransport's ForceAttemptHTTP2, which has made no request when the run's first Dials
// takes it, chooses its protocols at its first request, under Dials as with no Dials: a TLS config
// put in whole after Dials speaks HTTP/2 under it and after it, and in a later test that calls no
// Dials, after one that made no request; GODEBUG http2client=0 set after Dials speaks HTTP/1.1; and
// RegisterProtocol("https", ...) after Dials goes through. The planted red: the idle connections
// closed whatever chose says, and the four go as chosen at Dials: HTTP/1.1, HTTP/1.1, HTTP/2.0 and a
// panic.
//
// What it costs when this fails: a test that calls Dials changes the protocol the stock transport
// speaks, in that test and every later one, so a test passes on HTTP/1.1 that the code meets as
// HTTP/2 in production, or the other way round.
func TestAStockTransportChoosesAtItsFirstRequestUnderDialsAsWithNone(t *testing.T) { //nolint:paralleltest // serial: it sets http.DefaultTransport, and Dials holds it.
	s, roots := h2Server(t)
	trust := func(tr *http.Transport) {
		tr.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	}
	protoNow := func(t *testing.T, _ *http.Transport) string { t.Helper(); return protoOf(t, s.URL) }
	trustAndGet := func(t *testing.T, tr *http.Transport) string { t.Helper(); trust(tr); return protoOf(t, s.URL) }
	none := func(*testing.T, *http.Transport) string { return "none" }
	for _, row := range []struct { //nolint:paralleltest // serial: each row sets http.DefaultTransport.
		name, want string
		before     func(*http.Transport)
		under      func(*testing.T, *http.Transport) string // after Dials, in the test
		later      func(*testing.T, *http.Transport) string // after the test
	}{
		{"a TLS config put in whole after", "HTTP/2.0 HTTP/2.0", nil, trustAndGet, protoNow},
		{"a TLS config put in whole in a later test", "none HTTP/2.0", nil, none, trustAndGet},
		{"GODEBUG set after", "HTTP/1.1 none", trust, func(t *testing.T, tr *http.Transport) string {
			t.Helper()
			t.Setenv("GODEBUG", "http2client=0")
			return protoNow(t, tr)
		}, none},
		{"https registered after", "registered none", nil,
			func(_ *testing.T, tr *http.Transport) (said string) {
				defer func() {
					if p := recover(); p != nil {
						said = fmt.Sprint(p)
					}
				}()
				tr.RegisterProtocol("https", roundTripper(func(*http.Request) (*http.Response, error) { return nil, errors.New("unused") }))
				return "registered"
			},
			none},
	} {
		t.Run(row.name, func(t *testing.T) {
			got := map[bool]string{}
			for _, held := range []bool{false, true} {
				t.Run(fmt.Sprint("held ", held), func(t *testing.T) {
					tr := &http.Transport{Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true}
					if row.before != nil {
						row.before(tr)
					}
					inDefault(t, tr)
					var under string
					failed := guarded(t, func(g *guardTB) {
						if held {
							Dials(g)
						}
						under = row.under(t, tr)
					})
					got[held] = strings.Join(append(failed, under, row.later(t, tr)), " ")
				})
			}
			if got[false] != row.want || got[true] != row.want {
				t.Errorf("with no Dials it went %q, and under Dials %q; want %q both", got[false], got[true], row.want)
			}
		})
	}
}

// TestACopiedTransportChoosesAtItsFirstRequestInTheTest: a transport that dials TLS through a
// function of its own, with the stock ForceAttemptHTTP2 and a TLS config that trusts a loopback
// HTTP/2 server, which has made no request when the run's first Dials takes it, is copied by Dials,
// and the copy has not chosen its protocols at that Dials: it chooses at its first request in the
// test, from the fields it holds and the GODEBUG of that moment. With nothing set after Dials it
// speaks HTTP/2, as the transport does with no Dials. With GODEBUG http2client=0 set after Dials, or
// ForceAttemptHTTP2 written false through the variable, the copy's request fails, through one dial
// of the guard, where with no Dials the transport speaks HTTP/1.1: Clone had the transport choose
// HTTP/2 at Dials, which wrote h2 into its TLS config, and the copy carries that config but not the
// choice. GODEBUG set before the run's first Dials, on the transport with no request made, gives
// HTTP/1.1 with Dials and without. But where the transport chose HTTP/2 by a request of its own
// before it, GODEBUG or ForceAttemptHTTP2 false set before Dials fails the copy's request too, as h2
// is in the config the copy carries, where with no Dials the transport keeps HTTP/2. The planted
// reds: Dials closing the copy's idle connections as it makes it, so the copy chooses at Dials and
// says so, failing every row; and Dials dropping the copy's NextProtos, so the copy speaks HTTP/1.1
// under each change, failing the four rows that fail.
//
// What it costs when this fails: Dials' doc says when the copy chooses, and a test that sets
// GODEBUG after Dials on such a transport meets what the doc says, a failed request, not another
// protocol.
func TestACopiedTransportChoosesAtItsFirstRequestInTheTest(t *testing.T) { //nolint:paralleltest // serial: it sets http.DefaultTransport, and Dials holds it.
	s, roots := h2Server(t)
	for _, row := range []struct { //nolint:paralleltest // serial: each row sets http.DefaultTransport.
		name, none, held string
		before           func(*testing.T, *http.Transport) // before Dials, on the transport made, or nil
		after            func(*testing.T, *http.Transport) // after Dials, on the transport in the variable
	}{
		{"nothing set after", "chose false HTTP/2.0 dials 0", "chose false HTTP/2.0 dials 1", nil, func(*testing.T, *http.Transport) {}},
		{"GODEBUG set after", "chose false HTTP/1.1 dials 0", "chose false fails dials 1", nil, func(t *testing.T, _ *http.Transport) {
			t.Helper()
			t.Setenv("GODEBUG", "http2client=0")
		}},
		{"ForceAttemptHTTP2 false written after", "chose false HTTP/1.1 dials 0", "chose false fails dials 1", nil, func(_ *testing.T, in *http.Transport) {
			in.ForceAttemptHTTP2 = false
		}},
		{"GODEBUG set before, with no request", "chose false HTTP/1.1 dials 0", "chose false HTTP/1.1 dials 1", func(t *testing.T, _ *http.Transport) {
			t.Helper()
			t.Setenv("GODEBUG", "http2client=0")
		}, func(*testing.T, *http.Transport) {}},
		{"GODEBUG set before, after a request", "chose true HTTP/2.0 dials 0", "chose false fails dials 1", func(t *testing.T, tr *http.Transport) {
			t.Helper()
			choseByRequest(t, tr, s.URL)
			t.Setenv("GODEBUG", "http2client=0")
		}, func(*testing.T, *http.Transport) {}},
		{"ForceAttemptHTTP2 false set before, after a request", "chose true HTTP/2.0 dials 0", "chose false fails dials 1", func(t *testing.T, tr *http.Transport) {
			t.Helper()
			choseByRequest(t, tr, s.URL)
			tr.ForceAttemptHTTP2 = false
		}, func(*testing.T, *http.Transport) {}},
	} {
		t.Run(row.name, func(t *testing.T) {
			got := map[bool]string{}
			for _, held := range []bool{false, true} {
				t.Run(fmt.Sprint("held ", held), func(t *testing.T) {
					cfg := &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
					tr := &http.Transport{ForceAttemptHTTP2: true, TLSClientConfig: cfg, DialTLSContext: (&tls.Dialer{Config: cfg}).DialContext}
					inDefault(t, tr)
					var said string
					failed := guarded(t, func(g *guardTB) {
						if row.before != nil {
							row.before(t, tr)
						}
						dials := func() int { return 0 }
						if held {
							dials = Dials(g).Loopback
						}
						in, ok := http.DefaultTransport.(*http.Transport)
						if !ok {
							t.Fatalf("http.DefaultTransport is %T; want an *http.Transport", http.DefaultTransport)
						}
						chose := chose(in)
						row.after(t, in)
						proto := protoOf(t, s.URL)
						if !strings.HasPrefix(proto, "HTTP/") {
							t.Logf("the request failed: %s", proto)
							proto = "fails"
						}
						said = fmt.Sprintf("chose %v %s dials %d", chose, proto, dials())
					})
					got[held] = strings.Join(append(failed, said), " ")
				})
			}
			if got[false] != row.none || got[true] != row.held {
				t.Errorf("with no Dials it went %q, and under Dials %q; want %q, then %q", got[false], got[true], row.none, row.held)
			}
		})
	}
}

// choseByRequest has tr choose its protocols through a request of its own to url, which speaks
// HTTP/2, then closes its idle connections, so the next request dials again.
func choseByRequest(t *testing.T, tr *http.Transport, url string) {
	t.Helper()
	if proto := protoOf(t, url); proto != "HTTP/2.0" {
		t.Fatalf("the transport's own request before Dials gave %q; want HTTP/2.0", proto)
	}
	tr.CloseIdleConnections()
}

// TestAFreshTransportChoosesAtTheRunsFirstDials: a fresh transport with timeouts alone in
// http.DefaultTransport, which has made no request when the run's first Dials takes it, chooses its
// protocols then, before the write that would turn HTTP/2 off, so it speaks HTTP/2 to a loopback
// server through the guard, and again after the test; one whose empty TLSNextProto turns HTTP/2 off
// speaks HTTP/1.1 in both. The trust in the server's certificate is put in after Dials, which
// a transport no Dials took would choose HTTP/1.1 for at its first request: the case that still
// differs, as Dials' doc says. Each row runs again with chose finding no once, as on a Go that names it
// otherwise, and goes the same way. The planted reds: forward before the close, and the first row
// speaks HTTP/1.1; HTTP/2 set in its Protocols, and the second speaks HTTP/2.
//
// What it costs when this fails: a test that calls Dials changes the protocol the code's own
// transport speaks, in that test and every later one, so a test passes on HTTP/1.1 that the code
// meets as HTTP/2 in production, or the other way round.
func TestAFreshTransportChoosesAtTheRunsFirstDials(t *testing.T) { //nolint:paralleltest // serial: it sets http.DefaultTransport, and Dials holds it.
	s, roots := h2Server(t)
	for _, field := range []string{onceField, "nowhere"} { //nolint:paralleltest // serial: each sets http.DefaultTransport.
		for _, row := range []struct {
			name string
			tr   func() *http.Transport
			want string
		}{
			{"timeouts alone", func() *http.Transport {
				return &http.Transport{TLSHandshakeTimeout: time.Minute, ResponseHeaderTimeout: time.Minute}
			}, "HTTP/2.0"},
			{"HTTP/2 turned off", func() *http.Transport {
				return &http.Transport{TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{}}
			}, "HTTP/1.1"},
		} {
			t.Run(field+" "+row.name, func(t *testing.T) {
				withOnceField(t, field)
				tr := row.tr()
				inDefault(t, tr)
				var under string
				var loopback int
				failed := guarded(t, func(g *guardTB) {
					d := Dials(g)
					if tr.TLSClientConfig == nil {
						tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
					}
					tr.TLSClientConfig.RootCAs = roots
					under = protoOf(t, s.URL)
					loopback = d.Loopback()
				})
				after := protoOf(t, s.URL)
				if under != row.want || after != row.want || loopback != 1 || len(failed) != 0 {
					t.Errorf("the transport spoke %q under Dials, through %d dials of the guard, and %q after, and the test failed with %q; want %q both times, through 1 dial, and no failure", under, loopback, after, failed, row.want)
				}
			})
		}
	}
}

// TestAConnectionPooledBeforeDialsIsDialedAgainThroughTheGuard: a transport with the stock
// ForceAttemptHTTP2 that made a request to a loopback server before Dials, so has chosen its
// protocols and pooled the connection, dials again through the guard for a request to that server
// under Dials, counted once, and again with chose finding no once. The planted red: no close where
// chose says the transport has chosen, and the request rides the pooled connection, 0 counted.
//
// What it costs when this fails: a connection dialed before the test carries the test's requests
// with no dial, so a host off the machine reached before Dials is reached again unrefused.
func TestAConnectionPooledBeforeDialsIsDialedAgainThroughTheGuard(t *testing.T) { //nolint:paralleltest // serial: it sets http.DefaultTransport, and Dials holds it.
	s := server(t)
	for _, field := range []string{onceField, "nowhere"} { //nolint:paralleltest // serial: each sets http.DefaultTransport.
		t.Run(field, func(t *testing.T) {
			withOnceField(t, field)
			inDefault(t, &http.Transport{Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true})
			before := get(t, http.DefaultClient, s.URL)
			var under string
			var loopback int
			failed := guarded(t, func(g *guardTB) {
				d := Dials(g)
				under = get(t, http.DefaultClient, s.URL)
				loopback = d.Loopback()
			})
			if before != "here" || under != "here" || loopback != 1 || len(failed) != 0 {
				t.Errorf("before Dials got %q, and under it %q through %d dials of the guard, and the test failed with %q; want here, here through 1, and no failure", before, under, loopback, failed)
			}
		})
	}
}

// TestTheForwardingDialCountsAndRefusesEachDialInOneTest: a test that dials twice to a loopback
// server and twice off the machine through the held transport's DialContext, the function Dials
// wrote, has each dial counted or refused: 2 counted, 2 refused, and the test fails once, naming
// both, and Main's run with them.
//
// What it costs when this fails: a test whose code dials more than once is held for its first dial
// alone, and a second dial off the machine goes unrefused or uncounted.
func TestTheForwardingDialCountsAndRefusesEachDialInOneTest(t *testing.T) { //nolint:paralleltest // serial: Dials holds http.DefaultTransport and calls t.Setenv.
	s := server(t)
	tally := ownRun(t)
	var loopback int
	var errs []error
	failed := guarded(t, func(g *guardTB) {
		d := Dials(g)
		tr, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			t.Errorf("http.DefaultTransport is a %T; want the stock *http.Transport", http.DefaultTransport)
			return
		}
		for range 2 {
			c, err := tr.DialContext(t.Context(), "tcp", s.Listener.Addr().String())
			if err == nil {
				_ = c.Close()
			}
			_, off := tr.DialContext(t.Context(), "tcp", offTarget)
			errs = append(errs, err, off)
		}
		loopback = d.Loopback()
	})
	if len(errs) != 4 || errs[0] != nil || errs[2] != nil || errs[1] == nil || errs[3] == nil {
		t.Errorf("the dials gave %v; want loopback made and off the machine refused, each time", errs)
	}
	if loopback != 2 || len(failed) != 1 || !strings.Contains(failed[0], "refused 2 dials") || len(tally.all()) != 2 {
		t.Errorf("the guard counted %d, the test failed with %q, and Main's run kept %q; want 2 counted, one failure naming 2 refused, and 2 kept", loopback, failed, tally.all())
	}
}

// TestDialsAndIsolatedWorkInEitherOrder: Isolated passes a test that called Dials before it or after
// it, as the variable Dials sets is read past while a Dials holds the transport. The planted red is
// Isolated with no reading past it: Dials then Isolated fails with TESTKIT_DIALS is set, and Clean
// drops it.
//
// What it costs when this fails: a test that checks its own isolation and holds its dials fails
// falsely, so one of the two is left out.
func TestDialsAndIsolatedWorkInEitherOrder(t *testing.T) { //nolint:paralleltest // serial: Dials holds http.DefaultTransport and calls t.Setenv.
	for _, first := range []string{"Dials", "Isolated"} { //nolint:paralleltest // serial: Dials holds http.DefaultTransport.
		t.Run(first+" first", func(t *testing.T) {
			var says []string
			failed := guarded(t, func(g *guardTB) {
				if first == "Isolated" {
					says = append(says, isolatedSays(&recordTB{TB: t}))
				}
				Dials(g)
				says = append(says, isolatedSays(&recordTB{TB: t}))
			})
			if strings.Join(says, "") != "" || len(failed) != 0 {
				t.Errorf("Isolated said %q, and the test failed with %q; want both passed", says, failed)
			}
		})
	}
}
