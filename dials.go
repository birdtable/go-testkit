package testkit

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// Dials holds t's dials to loopback, and makes a dial the code under test drops the error of still fail t. A dial
// through it to loopback is let through and counted; a dial to any other address is refused before it is made,
// and fails t at its end, naming the address, whatever the code did with the error. It holds two ways to dial:
// DialContext, for code that takes a dial function (an http.Transport's DialContext, a client's dial option), and
// http.DefaultTransport, the transport itself, not the variable: for t's time it dials through DialContext, with
// no proxy, so http.DefaultClient, http.Get and a client or RoundTripper that took the transport before Dials, at
// init or in TestMain, are held too. At t's end the transport dials and proxies as it did.
//
// To hold it, the first Dials writes its DialContext and Proxy once, each to a function that dials through the Dials
// holding it, or gives no proxy, and with none calls the transport's own; later, each test's start and end is an
// atomic store, so only a goroutine using it at that first write, one started before t or leaked earlier, races a
// write. The transport chooses its protocols once, at the first call that needs them, its first request, Clone,
// CloseIdleConnections and NewClientConn among them, from what it and the process's GODEBUG (http2client and the
// like) hold then, and Dials leaves that to it, closing idle connections only once it has chosen. With none of
// ForceAttemptHTTP2, Protocols, TLSNextProto, TLSClientConfig, DialContext and Dial set (&http.Transport{}), the
// write would turn HTTP/2 off, so the run's first Dials closes idle connections, so has it choose, before the write;
// so too, on a Go whose net/http names that once otherwise, for every transport. Where it dials TLS through a
// function of its own (DialTLSContext or DialTLS), or http.DefaultTransport is not an *http.Transport, Dials puts a
// guarded copy in the variable for t's time, then the one it found, two writes that race a goroutine leaked past t
// reading it. Clone, making it, has a transport that dials TLS choose at the run's first Dials. The copy holds the
// fields the transport held at that Dials, the "h2" a choice of HTTP/2 wrote in its TLS config among them, not the
// choice: it chooses at its first request in t, from those and the GODEBUG of then, so GODEBUG or a field set after
// Dials can fail its requests (http2client=0, to an HTTP/2 server). Set before the run's first Dials, they hold on a
// transport that has made no request; one that chose HTTP/2 by a request of its own before it fails under Dials even
// so, where with no Dials it keeps HTTP/2. On a transport that chose at Dials, a TLS config, GODEBUG or
// RegisterProtocol("https", ...) after is not chosen for, and it may speak HTTP/2 where it would have spoken
// HTTP/1.1, or the reverse; and where each of the six fields that was set is zero again after the write, before the
// first request, the DialContext written turns HTTP/2 off.
//
// A dial is let through when its network is tcp, tcp4, tcp6, udp, udp4 or udp6, its port a number, and its host a
// loopback address (127.0.0.0/8, ::1) or the name localhost, dialed as 127.0.0.1, then ::1, as the network
// allows. Every other name and network, a Unix socket's among them, is refused, and no name is looked up.
// Loopback counts each dial let through, made or not.
//
// A refused dial fails Main's run too, beside t: Main returns 1 or more and an error naming each address refused,
// so a dial a goroutine of t makes after t ended, through DialContext or a transport or client that holds it,
// which t can no longer report, still fails the run. Outside Main's run it fails t alone. As the transport is the
// process's, Dials may not be used in a parallel test, or one whose parent is: it calls t.Setenv, which panics
// there. A second Dials while one holds the transport fails t. The variable it sets, TESTKIT_DIALS, is Isolated's
// to read past and Clean's to drop.
//
// What it cannot see, each as it is: a raw syscall (syscall.Connect) and cgo's own connect, which go past Go's net
// package; a child process, whose dials are its own; a dial the code makes with a dialer it builds without
// DialContext: net.Dial, a net.Dialer of its own, or an http.Transport of its own, a clone of http.DefaultTransport
// among them, and so an http.Client whose Transport is one, http.DefaultClient with a Transport of its own among
// them; a DialContext or DialTLSContext the code writes to the held transport after Dials; a protocol registered on
// the transport (RegisterProtocol), HTTP/3 or x/net/http2, which dials by itself, or, for https after a choice of
// HTTP/2, panics; a request on a connection the transport opened before Dials and had in use as Dials took it, or
// opened as the first Dials took it, before its write, which needs no dial; where Dials puts a copy in the variable,
// a client or RoundTripper that took the transport before Dials; and a dial through http.DefaultTransport,
// http.DefaultClient or http.Get after t ended, which Dials no longer holds, so a goroutine leaked past t dials
// unheld. NoNetwork refuses all of them at the system on macOS and Linux, counting none.
func Dials(t testing.TB) *DialGuard {
	t.Helper()
	t.Setenv(dialsVar, "held") // panics in a parallel test, as the transport is the process's
	g := &DialGuard{run: runRefused.Load()}
	if !transportHolder.CompareAndSwap(nil, g) {
		t.Fatalf("testkit: Dials: another Dials holds http.DefaultTransport already")
	}
	end := g.hold(http.DefaultTransport)
	t.Cleanup(func() {
		transportHolder.Store(nil)
		end()
		g.mu.Lock()
		g.ended = true
		refused := slices.Clone(g.refused)
		g.mu.Unlock()
		if len(refused) > 0 {
			t.Errorf("testkit: Dials refused %d dials, which fail the test whatever the code did with the error: %s", len(refused), strings.Join(refused, ", "))
		}
	})
	return g
}

// hold holds was, http.DefaultTransport, for g, which transportHolder holds already, and is what
// lets go of it at the test's end: in place, where it is an *http.Transport with no TLS dial of its
// own, and else by a copy put in the variable.
func (g *DialGuard) hold(was http.RoundTripper) (end func()) {
	if base, ok := was.(*http.Transport); ok && base.DialTLSContext == nil && base.DialTLS == nil { //nolint:staticcheck // a transport's deprecated DialTLS is read, as the transport reads it
		closeIdle := func() { // where the choice is made or a write would move it; else nothing is pooled
			if chose(base) || choiceReadsDials(base) {
				base.CloseIdleConnections()
			}
		}
		closeIdle() // first, so the once chooses as it would, unwritten, and no connection from before carries a request it holds
		forward(base)
		return closeIdle
	}
	tr := g.transport(was)
	http.DefaultTransport = tr
	return func() {
		http.DefaultTransport = was
		tr.CloseIdleConnections()
	}
}

// forwardMu serializes forward, so two never write one transport's fields at once.
var forwardMu sync.Mutex //nolint:gochecknoglobals // the transport it guards is the process's

// forward makes base's DialContext and Proxy each a function that asks transportHolder at each
// call, where they are not one already: a dial goes through the Dials that holds the transport, and
// else through base's own DialContext, its deprecated Dial, or a net.Dialer of its own, as base
// would dial; a proxy is none while a Dials holds it, and else base's own. A Proxy that is nil gives
// no proxy, so it is left as it is.
func forward(base *http.Transport) {
	forwardMu.Lock()
	defer forwardMu.Unlock()
	if !sameFunc(base.DialContext, heldDial(nil)) {
		own := base.DialContext
		if dial := base.Dial; own == nil && dial != nil { //nolint:staticcheck // a transport's deprecated Dial is read, as the transport reads it
			own = func(_ context.Context, network, address string) (net.Conn, error) { return dial(network, address) }
		}
		if own == nil {
			var d net.Dialer
			own = d.DialContext
		}
		base.DialContext = heldDial(own)
	}
	if base.Proxy != nil && !sameFunc(base.Proxy, heldProxy(nil)) {
		base.Proxy = heldProxy(base.Proxy)
	}
}

// heldDial is a DialContext that dials through the Dials that holds the transport, and else
// through own.
func heldDial(own func(context.Context, string, string) (net.Conn, error)) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if g := transportHolder.Load(); g != nil {
			return g.DialContext(ctx, network, address)
		}
		return own(ctx, network, address)
	}
}

// heldProxy is a Proxy that gives no proxy while a Dials holds the transport, and else own's.
func heldProxy(own func(*http.Request) (*url.URL, error)) func(*http.Request) (*url.URL, error) {
	return func(r *http.Request) (*url.URL, error) {
		if transportHolder.Load() != nil {
			return nil, nil //nolint:nilnil // a nil URL and no error is no proxy, as http.Transport reads a Proxy
		}
		return own(r)
	}
}

// sameFunc is whether f and kind are made by one function literal, which their code is: so whether
// a transport's field is a function forward wrote.
func sameFunc[F any](f, kind F) bool {
	v := reflect.ValueOf(f)
	return !v.IsNil() && v.Pointer() == reflect.ValueOf(kind).Pointer()
}

// dialsVar is the variable Dials sets through t.Setenv, which refuses a parallel test. It is
// testkit's own, and Clean hands it to no child; Isolated reads past it while a Dials holds the
// transport.
const dialsVar = "TESTKIT_DIALS"

// transportHolder is the DialGuard that holds http.DefaultTransport, or nil.
var transportHolder atomic.Pointer[DialGuard] //nolint:gochecknoglobals // http.DefaultTransport is the process's, so its transportHolder is too

// runRefused is the tally of the Main run in force, which each DialGuard made in it adds its
// refusals to, or nil outside Main's run.
var runRefused atomic.Pointer[refusals] //nolint:gochecknoglobals // Main's run is the process's

// refusals is a list of the dials refused, each its network and address.
type refusals struct {
	mu   sync.Mutex
	list []string
}

func (r *refusals) add(dial string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.list = append(r.list, dial)
}

func (r *refusals) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.list)
}

// DialGuard is the guard Dials makes for a test.
type DialGuard struct {
	run *refusals // Main's run's tally, or nil

	mu       sync.Mutex
	ended    bool // the test's cleanup ran, so a refusal goes to the run alone
	loopback int
	refused  []string
}

// DialContext dials address over network, as net.Dialer's DialContext does, where Dials lets the
// dial through, and else refuses it without dialing, with an error that names it.
func (g *DialGuard) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	targets, err := loopbackOf(network, address)
	g.mu.Lock()
	if err != nil {
		if !g.ended {
			g.refused = append(g.refused, network+" "+address)
		}
		g.mu.Unlock()
		if g.run != nil {
			g.run.add(network + " " + address)
		}
		return nil, err
	}
	g.loopback++
	g.mu.Unlock()
	var d net.Dialer
	var c net.Conn
	for _, target := range targets {
		if c, err = d.DialContext(ctx, network, target); err == nil {
			return c, nil
		}
	}
	return nil, err //nolint:wrapcheck // net.Dialer's own error, as DialContext promises
}

// Loopback is the count of dials g let through.
func (g *DialGuard) Loopback() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.loopback
}

// transport is a copy of was, or a new transport where was is not one, that dials through g alone,
// with no proxy, so no loopback proxy carries a request off the machine.
func (g *DialGuard) transport(was http.RoundTripper) *http.Transport {
	tr := &http.Transport{}
	if base, ok := was.(*http.Transport); ok {
		tr = base.Clone()
	}
	tr.Proxy, tr.GetProxyConnectHeader, tr.OnProxyConnectResponse = nil, nil, nil
	tr.Dial, tr.DialTLS, tr.DialTLSContext = nil, nil, nil //nolint:staticcheck // the deprecated fields are cleared too, as a transport would use them
	tr.DialContext = g.DialContext
	return tr
}

// loopbackOf is what Dials dials for a dial to address over network, each a loopback address and
// the port, parsed: the address itself where its host is a loopback address, and 127.0.0.1 then ::1
// where it is localhost, as network allows. Any other network, host or port is an error that names
// the dial, and nothing is looked up.
func loopbackOf(network, address string) ([]string, error) {
	refused := func(why string) error {
		return fmt.Errorf("testkit: Dials refused a dial to %s over %s: %s, and it lets through tcp and udp to loopback alone", address, network, why)
	}
	if !slices.Contains([]string{"tcp", "tcp4", "tcp6", "udp", "udp4", "udp6"}, network) {
		return nil, refused("the network is not tcp or udp")
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, refused(err.Error())
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return nil, refused("the port is not a number")
	}
	var hosts []netip.Addr
	if host == "localhost" {
		if !strings.HasSuffix(network, "6") {
			hosts = append(hosts, netip.MustParseAddr("127.0.0.1"))
		}
		if !strings.HasSuffix(network, "4") {
			hosts = append(hosts, netip.IPv6Loopback())
		}
	} else {
		ip, err := netip.ParseAddr(host)
		if err != nil || !ip.IsLoopback() {
			return nil, refused("the host is not loopback")
		}
		hosts = append(hosts, ip)
	}
	targets := make([]string, 0, len(hosts))
	for _, ip := range hosts {
		targets = append(targets, netip.AddrPortFrom(ip, uint16(p)).String())
	}
	return targets, nil
}
