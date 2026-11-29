package testkit

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// Dials holds t's dials to loopback, and makes a dial the code under test drops the error of still
// fail t. A dial through it to loopback is let through and counted; a dial to any other address is
// refused before it is made, and fails t at its end, naming the address, whatever the code did with
// the error. It holds two ways to dial: DialContext, for code that takes a dial function (an
// http.Transport's DialContext, a client's dial option), and http.DefaultTransport, which it
// replaces for t's time with a transport that dials through DialContext, with no proxy, so
// http.DefaultClient and http.Get are held too. t's cleanup puts back the transport it found, so a
// later test gets it back.
//
// A dial is let through when its network is tcp, tcp4, tcp6, udp, udp4 or udp6, its port a number,
// and its host a loopback address (127.0.0.0/8, ::1) or the name localhost, which it dials as
// 127.0.0.1 and then as ::1, as the network allows, without a lookup. Every other name is refused
// without a lookup, so no name lookup leaves the machine either, and so is every other network, a
// Unix socket's among them. Loopback counts each dial let through, made or not.
//
// A refused dial fails Main's run too, beside t: Main returns a code of 1 or more and an error that
// names each address refused, so a dial a goroutine of t makes after t ended, through DialContext or
// a transport or client that holds it, which t can no longer report, still fails the run. Outside
// Main's run it fails t alone. As the transport is the process's, Dials may not be used in a
// parallel test, or in one whose parent is parallel: it calls t.Setenv, which panics there. A
// second Dials while one holds the transport fails t.
//
// What it cannot see, each as it is: a raw syscall (syscall.Connect) and cgo's own connect, which go
// past Go's net package; a child process, whose dials are its own; a dial the code makes with a
// dialer it builds without DialContext, net.Dial, a net.Dialer of its own or an http.Transport of its
// own; and a dial through http.DefaultTransport, http.DefaultClient or http.Get after t ended, as an
// http.Client reads http.DefaultTransport at each request, and t's cleanup put back the one it found,
// so a goroutine leaked past t dials through that, unheld. NoNetwork refuses all of them at the
// system, on macOS and Linux, though it counts none.
func Dials(t testing.TB) *DialGuard {
	t.Helper()
	t.Setenv(dialsVar, "held") // panics in a parallel test, as the transport is the process's
	g := &DialGuard{run: runRefused.Load()}
	if !transportHolder.CompareAndSwap(nil, g) {
		t.Fatalf("testkit: Dials: another Dials holds http.DefaultTransport already")
	}
	was := http.DefaultTransport
	tr := g.transport(was)
	http.DefaultTransport = tr
	t.Cleanup(func() {
		http.DefaultTransport = was
		transportHolder.Store(nil)
		tr.CloseIdleConnections()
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

// dialsVar is the variable Dials sets through t.Setenv, which refuses a parallel test. It is
// testkit's own, and Clean hands it to no child.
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
