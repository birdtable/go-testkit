package main

import (
	"bytes"
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"
)

// Ceiling is the most non-test Go lines testkit's modules may hold together, as Size counts them:
// 4261, the measured count at the head of the pull request that adds this command (main ca267fc, the
// root 3321 and contain 940). A change past it raises it by its measured rise, with the reason here, as go-proc's
// Ceiling is raised.
//
// Raised by 881 to 5142, by measure, for the taskfile module and cmd/apigate: taskfile, a module of its own, is 485
// (taskfile/taskfile.go), and cmd/apigate, go-proc's gate/api.sh in Go, adds 396 to the root's
// count (cmd/apigate/main.go). contain is 940, as before.
//
// Raised by 27 to 5169, by measure, for the build on aix, illumos and solaris: hold.go adds 16 for NoHold and the skip, and hold_nofifo.go, HoldRead's
// error on those three systems, is 11. The rename to go-testkit moves no line.
//
// Raised by 8 to 5177, by measure, for the marks check: cmd/apigate's marks check refuses a listed
// name whose doc says Experimental, as go-console's shell gate did, and its doc says so.
//
// Raised by 33 to 5210, by measure, for Interrupted, the context a child of
// RerunInterrupted takes its interrupt by, with the handler installed before the ready line, and its
// doc, which says that order is the promise and why (rerun.go).
//
// Raised by 12 to 5222, by measure, for doc lines alone: Isolate, Main, HoldRead,
// Binary.Path and ShortDir each say their folder is named as made, not resolved, so on macOS it is
// under /var and not /private/var, and that a test comparing paths resolves with EvalSymlinks.
//
// Raised by 12 to 5234, by measure, for doc lines alone: contain, taskfile and cmd/apigate each say
// what they are built on, what they add and what the caller configures (14 lines), and two comments
// lose a line each where an issue citation came out.
//
// Raised by 211 to 5445, by measure, for BuildAt, which builds a program at an earlier commit for an
// upgrade test: buildat.go is 183, the ref and package refusals, git rev-parse and git archive
// unpacked through an os.Root, and its doc; binary.go adds 28, compile building a BuildAt's tree from
// its folder with GOWORK=off, and modRoot and importPath, which resolve and BuildAt share.
//
// Raised by 528 to 5973, by measure, for NoNetwork, the network guard: nonetwork.go is the option, its
// probe and its doc of what it does and does not promise (128); nonetwork_darwin.go is the sandbox_init
// call by name with no cgo, and its profile (93); nonetwork_linux.go is the two-step rerun into a user
// and network namespace, loopback brought up, the ready pipe and the passing on of signals (272);
// nonetwork_windows.go and nonetwork_other.go are the refusal elsewhere (17 each); and doc.go's
// paragraph names it (1). The .s trampolines are not Go lines.
//
// Raised by 19 to 5992, by measure, for NoNetwork's Go resolver on Linux: nonetwork_linux.go's
// withGoResolver appends netdns=go to the rerun's GODEBUG, keeping the caller's settings (17), and
// nonetwork.go's doc says so and narrows the limit to programs that are not Go (2).
//
// Raised by 136 to 6128, by measure, for BuildAt reading the old tree raw, from the second review
// of v0.4.0: buildat.go is 319, up from 183. git archive and its tar reader give way to git ls-tree
// -r -z, its parser, and git cat-file --batch, streamed through an os.Root, so no filter or attribute
// of the repository applies; every git call is given GIT_NO_LAZY_FETCH=1, and a tree a partial clone
// lacks is refused, saying so, and only a missing object is said so; and the doc says what the tree
// holds and which git the promise needs.
//
// Raised by 9 to 6137, by measure, for Isolate's refusal of NoNetwork: conf's guard flag, which NoNetwork
// sets, and Isolate's check, its error and its doc (testkit.go, 9); NoNetwork's doc keeps its lines.
//
// Raised by 4 to 6141, by measure, for a guard step's error ending the run: noNetwork takes its step as
// a parameter, ends the run on any error with a code of 1 or more, and its doc says so (nonetwork.go).
//
// Raised by 9 to 6150, by measure, for the guard's interface check on Linux: wayOut counts only the
// interfaces that are up and names the first way out, a run in another namespace that fails it refuses
// rather than nest again, and extraInterfaces is the add-only seam its tests use (nonetwork_linux.go).
//
// Raised by 9 to 6159, by measure, for the guard's marker in the tests' environment: NoNetwork keeps
// guardVar and isolate puts the guard's own value of it there once the tests checked in, so a fuzz worker
// or a helper child does not nest (testkit.go, nonetwork.go); guardVar's doc, moved to nonetwork.go to be
// read on every system, and NoNetwork's say so.
//
// Raised by 15 to 6174, by measure, for NoNetwork beside contain as uid 0: NoNetwork's doc says what a
// uid 0 caller's tests hold and that NoNetwork goes first (4), and namespaceRefused, the refusal's
// wording, says so to a uid 0 caller refused with no permission (nonetwork_linux.go, 11).
//
// Raised by 7 to 6181, by measure, for tests that cannot read their network namespace on Linux: the run
// refuses, naming the link and its error, rather than nest again, and runNetLink is the seam its test
// names a link of no namespace by (nonetwork_linux.go).
//
// Raised by 12 to 6193, by measure, for the uid 0 refusal's two causes: namespaceRefused says to put
// NoNetwork first only inside contain's containment, read by containedVar, and names a container's
// seccomp profile outside it; runGuarded takes the caller's uid, which the namespace's root is not; and
// the docs say guardedFrom is set before the probe, and a child probes again (nonetwork_linux.go, nonetwork.go).
//
// Raised by 30 to 6223, by measure, for options only Main acts on, refused where they would be ignored:
// mainOnly, which reads conf's flags and names NoNetwork, Before or RerunEnv, takes the place of Isolate's
// errIsolateGuard, with the Before and RerunEnv docs saying who refuses them (testkit.go, 21); Build
// refuses through refusedPkg (binary.go, 4); BuildAt fails the test (buildat.go, 4); and NoNetwork's doc
// says Build and BuildAt refuse it too (nonetwork.go, 1).
//
// Raised by 16 to 6239, by measure, for the release tier's time on macOS: BuildAt reads the test's
// folder in one place and buildAtIn resolves from a folder it is given, so BuildAt's own tests that
// need no chdir run in parallel (buildat.go, 7); and modRootOf is modRoot from a given folder, which
// modRoot and sourceAt share (binary.go, 9).
//
// Raised by 365 to 6604, by measure, for RequireMain, the check that every package's TestMain calls
// Main: requiremain.go is 363, go list -e -json for darwin, linux and windows with GOARCH=amd64 and cgo
// off, the TestMain and its call read with go/parser, the opt-out line, the file and build line that
// leave a TestMain out, a package a pattern names that a system builds nothing of passed, go's errors
// with the import they name, and its doc; and doc.go's two lines name it (2).
//
// Raised by 81 to 6685, by measure, for cmd/apigate's -before-head (main.go, 81): check 2's base
// from the head's parents, each read by git describe and the nearest to the head taken by git
// rev-list's count, so a gate run at its own tag holds the breaks since the tag before, with a line
// for each way git fails there, and the docs of the flag and of check 2.
//
// Raised by 85 to 6770, by measure, for check 2's base workspace (main.go, 85): baseWork writes a
// workspace for a module in a folder whose go.mod at the base requires the root, from the base's
// go.mod files, by go work init and edit, so contain's gate leaves gate/api.sh; modulePath, required
// and fields read a go.mod's module and require lines with the standard library alone, as the root
// takes nothing else; the gate's folder is taken by its real path; and check 2's doc says it.
//
// Raised by 534 to 7304, by measure, for canary, the planted fake secrets a test checks files,
// streams and values for: canary.go, the plant and its refusals, each value's needles in raw, hex,
// base64 at three alignments, URL escaping and UTF-16 with one hit for the two byte orders one byte
// apart, the chunked read that keeps a tail so a value across two chunks is found, the four checks
// and their report, the open that does not wait on a FIFO swapped in after the walk, the search of
// each path below the folder, the redaction that shows a value in a place, a path or an error as its
// name, the refusal of a check on a Set with nothing planted, and the package doc's limits. From 559,
// the read for removable code took out 35 lines (unreachable error branches, a helper the standard
// library has, a guard that guarded nothing and the two one-system open files), and the one hit for
// UTF-16's two byte orders added 10.
//
// Raised by 11 to 7315, by measure, for readGoMod (main.go, 11): baseWork's two go.mod reads go
// through one function that reads by filepath.Clean and returns nothing on an error, as before, so
// the two lines need no nolint directive.
//
// Raised by 5 to 7320, by measure, for canary's decimal needle (canary.go, 5): a value's bytes as
// fmt's %v prints a []byte or a [N]byte, one line of code and its constant, and three lines of the
// package doc, which names it and says Files reads no extended attribute or alternate data stream.
// Read for removable code: the needle is fmt's own %d of the bytes, the same list as %v, with
// its brackets cut, so no loop is added.
//
// Raised by 3 to 7323, by measure, for canary's package doc (canary.go, 3): a line under "What it
// does not see" for bytes a program decodes from a planted value, with the way round, Own of the
// bytes beside the text. Read for removable code: the change is doc only.
//
// Raised by 62 to 7385, by measure, for canary's Zip (canary.go, 62): Set.Zip, which opens the
// archive with archive/zip and reads each entry's name through Files' own name search, now inName
// with the check and place as arguments, and each entry's bytes through scan, the chunked read
// Reader uses; entry, which opens and closes one entry; CheckZip and the encrypted flag's bit; and
// the docs, the package's "What it does not see" among them, that name Zip and what it does not
// read. Read for removable code: no reader or search is added, a name and bytes go through the
// functions Files and Reader use, and entry keeps an entry's close error with its read error.
//
// Raised by 62 to 7447, by measure, for canary.go (48 lines of code, 10 of doc, 4 blank): redact
// names every run of 16 bytes or more of a needle, found through an index of each needle's 16-byte
// runs built as a value is planted, in place of whole needles only; and Files reads a link's target
// as text, the place "<path> (target)", through Root.Readlink. Read for removable code: redact's
// skip of a run that started a byte before is the one line not needed for the answer, and it keeps
// a long match from being walked once for each of its bytes, so it stays. Finding the runs is a
// function of its own, spans, to keep redact under the linter's bound on complexity.
//
// Raised by 72 to 7519, by measure, for v0.7.0's second review (canary.go, 72): fill, which reads a
// chunk and keeps the reader's own error, so scan ends cleanly on io.EOF alone and a short read
// fails (16); spans takes each whole needle under 16 bytes, the UTF-16 of a value of 3-byte
// characters, through a list of them made as a value is planted (20); Zip reads the archive's
// comment and each entry's through comment, and inName's search is inText, shared with it (21);
// Files reads the target of an irregular entry, a Windows junction, and reads nothing more where
// it has none (8); and Zip closes the reader archive/zip hands back with an error, through close,
// shared with the deferred close (7). Each count holds its docs. Read for removable code: fill is
// the loop io.ReadFull runs, without the change of error; a comment goes through the tally in place
// of scan, whose error a strings.Reader never gives and which would need a lint directive to drop.
//
// Raised by 118 to 7637, by measure, for Expect (canary.go, 118): Expected, Set's Expect and
// Expected's own, which clean and refuse each path, Expected's Files, and Files made a call of
// files, with their docs (64); the check that each expected path names a regular file and that each
// expected value was found in it, with its lines (34); file's excuse of an expected value's hits in
// its file's bytes, apart from the rest (10); scan's read made a function of its own, read, so file
// reports only the hits it keeps (5); and the package doc's sentence on Expect and three imports
// (5). Read for removable code: the Lstat check before the walk is the one part a later check also
// covers, as a path that is no regular file is never read and so fails as a value not there; it
// stays, so the line names what the path is in place of a missing value.
//
// Raised by 11 to 7648, by measure, for the expected file the walk saw (canary.go, 11): file checks,
// with os.SameFile, that an expected file open is the one the walk saw, and reads it only then (6);
// the errors import for that error (1); and two lines each of file's doc and Expect's, which say so
// and name a drive or a share among the paths refused (4). The refusal of a drive or a share is
// filepath.VolumeName in place of filepath.IsAbs, the same line. Read for removable code: a helper
// for the check was tried and cost 8 lines more than it in place.
//
// Raised by 146 to 7794, by measure, for sizecap (sizecap/sizecap.go, 146: 95 of code, 39 of doc, 12
// blank), a package of its own, for a consumer's ask: the package
// doc, which says what a side proves, what the count of bytes read does not see and why spaces are
// the safe default, and the imports (30); Option and Fill (16); Prove, its doc and its refusals of what it cannot prove (32) and the two
// sides, whose lines name the side and the sizes (19); side and the counting reader that cuts each
// input at its size and says when fill ended short (35); and the reader of spaces that holds no
// buffer (14). Read for
// removable code: the count of bytes read is the one check the ticket did not ask for; it stays, as
// without it a parser that refuses the filler before the cap passes the side at the cap.
//
// Raised by 74 to 7868, by measure, for Socket (socket.go, 74), a plant a consumer's Windows CI
// asked for: the package line, the imports and a blank (12); its doc, which says what the file is
// and what a read of it does on each system, why the path may be long and what is refused (13); the
// signature, t.Helper and the refusal of a path already taken (5); the folder under os.TempDir,
// removed with its error reported, and the listener made in it and closed with the file kept (21);
// the rename to path (3); the cleanup (6); and socketDir, which makes that folder and refuses it
// where the socket's path in it would pass SocketPathMax, with its doc and a blank (14). Read for
// removable code: the refusal of a taken path and socketDir's check are the two parts the ticket did
// not name. The first stays, as os.Rename replaces a file at path on every system without a word, so
// a plant would overwrite what the test wrote there; the second, as without it a long TMPDIR fails
// at the listen with the system's bind error, which names no limit.
//
// Raised by 11 to 7879, by measure, for v0.8.0's candidate read (canary.go, 6; sizecap.go, 5).
// Expect's doc says what the walk saw on each system, and that on a Windows volume with no object
// ids the check may fail every expected file; file's doc names the check and points there (6, all
// doc). Prove has fill make both sides' readers before it calls parse, through input in place of
// side, so a fill that refuses a side stops the test before any parse (1, with input a line shorter
// than side); its doc says so (1) and says that it proves where the cap is, not where the parse
// stops reading (4, with a blank). Read for removable code: input is side without the parse, and
// Prove's two calls of parse are the lines side held.
//
// Raised by 120 to 7999, by measure, for Expect on a Windows volume whose listing carries no file id
// (walked_windows.go, 99; walked_other.go, 21; canary.go, 0). walked_windows.go: the package line,
// the imports and a blank (11); the object-id flag with its doc (5); the two test seams with their doc
// (7); walked, which refuses by the volume's kind an open whose index is 0, then takes os.SameFile of
// the listing, then, where the volume keeps object ids, refuses, and where it keeps none, takes the
// file at the name, with its doc (37); sameAtName, the lstat at the name (13); fileIndex (12) and
// volume, the kernel32 call syscall does not export (14). walked_other.go is the os.SameFile check
// canary.go held, moved behind the same signature (21). canary.go's check became a call of walked and
// its error a named var, and Expect's doc says what holds on each volume (0, net). Read for removable
// code: the index-0 refusal is the case os.SameFile calls any two files one; the flag read keeps a
// file moved over an expected one on NTFS a swap, as the listing gives ids there; volume's kind names
// the refusal, which the ticket asked for.
//
// Raised by 19 to 8018, by measure, for Socket's fix (socket.go, 19): a dial to v0.8.0's plant
// could connect, as its listener, closed before Socket returned, lived on in a child another
// goroutine forked meanwhile until the child's exec. bindSocket binds the socket and never listens,
// on every system, with its doc and a blank (26); Socket's nine lines of listener become its call
// (-8); and Socket's doc says the plant is never a listener (1). Read for removable code: look is
// there for the test that copies the descriptor, and Socket hands it a func that does nothing; the
// ForkLock and the close-on-exec stay, as macOS has no SOCK_CLOEXEC, and without them a child forked
// between the socket's open and its mark keeps a copy past its exec.
//
// Raised by 15 to 8033, by measure, for Socket's close on Windows (socket_windows.go, 7;
// socket_other.go, 8): syscall.Close is CloseHandle there, which may not close a socket, so each system
// has its closeSocket, closesocket on Windows and close elsewhere, with the package line, the import and
// a doc in each. Read for removable code: syscall has no Closesocket off Windows, so the close cannot
// be one call in socket.go.
//
// Raised by 207 to 8240, by measure, for Dials, which fails a test whose code swallows a refused
// dial. dials.go is 196: the package line and imports (16); Dials' doc, of what it holds, lets
// through and cannot see (29); Dials, holding http.DefaultTransport and giving it back with the
// test's failure at its end (25); the variable it sets, the holder and the tally Main's run keeps
// (29); the guard's type, DialContext, Loopback and transport (57); and loopbackOf, the parsed check
// of network, port and host, localhost dialed as loopback with no lookup (40). testkit.go adds 9:
// run keeps the tally and fails on it (7), and Main's doc says so (2); doc.go and nonetwork.go a line
// each, naming it. Read for removable code: an http.Transport takes no guard but a dial function, and
// only a parsed host keeps a name's lookup off the network.
//
// Raised by 87 to 8327, by measure, for Dials holding the transport http.DefaultTransport points to
// in place, so a client that took it before the test is held, and for Isolated reading past the
// variable Dials sets. dials.go is 282, up 86: two imports, net/url and reflect (2); Dials' doc, of
// the transport held in place, the write that races and the ones that do not, and what it cannot
// see (14); Dials, hold, forward, heldDial, heldProxy and sameFunc, which write the transport's
// DialContext and Proxy once, each to a function that asks the holder at each call, and put a copy
// in the variable where the transport cannot be held in place (69); and the variable's doc (1).
// isolated.go adds 1: Isolated reads past TESTKIT_DIALS while a Dials holds the transport. Read for
// removable code: an http.Transport's fields are read unlocked, so only a function written once and
// an atomic holder change where it dials with no write that a leaked reader races; and the copy
// stays for a transport that is not an *http.Transport or whose TLS dial is its own.
//
// Raised by 32 to 8359, by measure, for the goroutines that pass a run's signals on, which now end
// when the wait that started them returns and are waited for, so a leak check after Main finds none:
// signal.Stop ends the delivery, not a range over the channel. nonetwork_linux.go adds 13:
// runGuarded's done channel, the select that ends on it, the wait and their comment (8), and
// signalsPassed, the seam its test sends a signal after, with its doc and its call (5). contain adds
// 19: contain_linux.go 11, passOn with its doc (20) less the two loops it stands for (9), and
// contain_windows.go 8, its wait's done channel, select, wait and comment. Read for removable code:
// the root requires nothing and contain requires the root at v0.5.0, so they share no helper without
// a new exported name.
//
// Raised by 1029 to 9388, by measure, for census, moved here whole from a consumer whose own total
// falls by the same once it drops its copy: the census of what std makes differ by system, beside
// cmd/apigate, which holds a module's own API to the same aim. census.go 281, the ports, the
// listings, Take and the TSV; decls.go 678, the parse of each file and the reach, unchanged; settle.go
// 70, Split, Settled and Reaches, the part of the consumer's checks that reads what the census read,
// so its decisions can live outside the package. Read for removable code: FirstClass, Packages and
// Of, exported there, are unexported here, and nothing of the consumer's decisions file came along.
//
// Raised by 110 to 9498, by measure, for cmd/census, the command that prints the census for the go
// on PATH, moved with census from the same consumer: main.go 107, the flags, the go tool in -C's
// folder with GOTOOLCHAIN=local, GOWORK=off and cgo off, go env and the report; and the three doc
// lines by which census, cmd/census and cmd/apigate point at each other. Read for removable code:
// it holds no check of its own, only the run of package census and its output.
//
// Raised by 43 to 9541, by measure, for Dials leaving the protocol choice to the transport:
// dials_once.go 35, chose with its doc (19), the once's field name a test names otherwise to run
// the fallback (4), choiceReadsDials with its doc (5), and the package line and imports; dials.go 8,
// hold's close made conditional and used at the test's end too (6), and the doc's two lines more on
// what still differs. Read for removable code: no exported field or method of http.Transport says
// whether its once ran, and closing to find out runs it, so the read is the one way short of
// writing ForceAttemptHTTP2, which the ruling leaves unwritten.
//
// Raised by 4 to 9545, by measure, for doc alone, before v0.10.0's tag: dials.go 2, Dials' doc
// naming NewClientConn among the calls that run the once and saying what the copy of a transport
// that dials TLS holds; census.go 1, ListEnv's doc naming GOENV=off and what it keeps out; and
// cmd/census's main.go 1, its doc pointing at ListEnv. Read for removable code: no code line is
// added, and GOENV=off joins ListEnv's existing line.
//
// Raised by 2 to 9547, by measure, for doc alone: dials.go 2, Dials' doc saying that the copy of a
// transport that dials TLS holds its fields but not its protocol choice, which it makes at its first
// request in the test, so GODEBUG or a field set after Dials can fail its requests. Read for
// removable code: no code line is added, and the doc's sentences on the copy are said once.
//
// Raised by 2 to 9549, by measure, for doc alone: dials.go 2, Dials' doc saying that GODEBUG and the
// fields set before the run's first Dials hold on a transport that has made no request, and that one
// which chose HTTP/2 by a request of its own fails under Dials even so. Read for removable code: no
// code line is added.
//
// Raised by 25 to 9574, by measure, for cmd/apigate finding the repository from -dir under a git
// hook: main.go 25, the package doc's paragraph on git's repository variables (5), run's doc one line
// longer for its environment (1), the gate's environ field and its blank line (2), withoutVars with
// its doc (9), and find's call of git rev-parse --local-env-vars, its stop and the filter (8). Read
// for removable code: git names its own variables, so the gate keeps no list of them.
//
// Raised by 279 to 9853, by measure, for fake's stand-ins ending with the test process that placed
// them and at a limit: fake.go 65, the package doc's paragraph on the two ends, the steps file's
// struct with its doc, the Builder's limit, both Withins and the file Program writes, each with its
// doc, and Program's refusal of a Within of 0 or less; main.go 25, parse reading the file and
// refusing one with no test process or no limit, Main's lock and quit; end.go 36, the guard and the
// earlier of the limit and the deadline; and the watch of the test process, one file to a family of
// systems: kqueue 39, Linux's pidfd 56 with pidfd_open's number in three files by table 19, Windows'
// process wait 29, and the rest's none 10. Read for removable code: Go's syscall package names no
// pidfd_open, and the module takes no golang.org/x/sys, so the numbers are the module's own.
//
// Raised by 117 to 9970, by measure, for Claim and SelfOnPath, each a new name its issue wrote, the
// rise approved before the push: claim.go 53 (Claim, the table of holds with its lock, related and
// release), selfonpath.go 54 (SelfOnPath, and selfOnPath's check of each name as the file it makes,
// its folder, its links and PATH), testkit.go 7 (conf's field, mainOnly's case beside RerunEnv's and
// isolate's call) and link.go 3 (NoLinks' words as one constant, which the refused link names).
//
// Raised by 7 to 9977, by measure, for the review's item 1 on that change: selfonpath.go 7
// (oneFileName, its doc and its blank line, reading each SelfOnPath name as given before Windows adds
// .exe, which made ".." the plain file "...exe"). A follow-on under 1% of the module, every line traced
// to that finding.
//
// Raised by 7 to 9984, by measure, for Socket's EXDEV fix: socket.go 7 (a path within SocketPathMax
// has its socket made where it ends up, so only a longer one is renamed from os.TempDir, and that
// rename's failure says both must be on one filesystem). 9984 is 4.6% over v0.10.0's 9545.
//
// Raised by 5 to 9989, by measure, for that fix's review: socket.go 5 (a path whose first byte is
// '@' is refused, as Linux would bind it as an abstract socket). 9989 is 4.7% over v0.10.0's 9545.
//
// Raised by 19 to 10008, by measure, for cmd/apigate's two fixes: main.go 19 (a failed run of
// apidiff has the gate write the run's own error, with the gate's cancellation where that stopped it,
// and apidiff is built for the host whatever GOOS and GOARCH the caller set). 10008 is 4.9% over
// v0.10.0's 9545, under the 5% line of 10022.
//
// Raised by 123 to 10131, by measure, for RerunPeak, the peak resident set size of a Rerun child
// (go-testkit#70), a new name its issue wrote: rerun.go 36 (RerunPeak and its doc; rerunHow, which
// carries a rerun's wrapper, hold and peak; and rerun's hold of the child before Wait and its read
// after it), peak_other.go 23 (the wait's rusage, off Windows), peak_darwin.go 4 and peak_unix.go 6
// (Maxrss's unit: bytes on macOS, KiB on Linux and the BSDs) and peak_windows.go 54 (a handle held
// from the start and K32GetProcessMemoryInfo's PeakWorkingSetSize after the wait). 10131 is 1.2% over
// v0.11.0's 10008.
//
// Raised by 43 to 10174, by measure, for ListAsHost, a RequireMain that lists a package whose
// dependency is built only with cgo: requiremain.go 42 (ListAsHost and its doc, listings, and
// findings.check, which lists one system and returns what a host listing logs as checked) and
// testkit.go 1 (conf's host). 10174 is 1.7% over v0.11.0's 10008.
//
// Raised by 119 to 10293, by measure, for RerunPeaks and RerunViaPeaks, a child's peak resident set
// size and, on macOS, its peak physical footprint (go-testkit#44): rerun.go 51 (Peaks, the two
// names and their docs, RerunPeak read through RerunPeaks, the wrapper's refusal shared, and rerun's
// footprint read before the reap), peak_darwin.go 59 (waitid with WNOWAIT and proc_pid_rusage's
// ri_lifetime_max_phys_footprint, through libSystem) and footprint_other.go 9 (no footprint off
// macOS). 10293 is 1.2% over v0.12.0's 10174.
//
// Raised by 21 to 10314, by measure, for cmd/apigate's build of apidiff by go build -o into the
// gate's own folder, not by go tool -n, so two gates at once on a cold build cache never run go's
// empty cache entry as apidiff: main.go 21 (build, its doc and its read of go env GOEXE, its call in
// run, and the package doc's line). 10314 is 1.4% over v0.12.0's 10174.
//
// Raised by 40 to 10354, by measure, for go-testkit#88, a Rerun child's wait for its output bounded
// on every path, 30 s by default, and RerunWaitDelay, a new name its issue wrote, the rise approved
// before the push: rerun.go 33 (RerunWaitDelay and its doc, conf.waitDelay, the WaitDelay kept on
// every path and read from the conf in force, the test's seam on the child's stdout, and Rerun's and
// RerunVia's doc of the wait) and testkit.go 7 (conf's field, mainOnly's case and isolate's refusal of
// a delay of 0 or less). 10354 is 0.4% over v0.13.0's 10314.
//
// Raised by 541 to 10895, by measure, for Build's hand-off of a test process's builds to the test
// processes it starts, by a folder this account alone can write, taken by the whole key and only
// through handles opened without following a link: handoff.go 238 (the folder's variable, the key,
// record, take and the copy out), handoff_windows.go 209 (the open that follows no link, the DACL read
// in this package, as go-testkit imports nothing, and the folder and entries made with this account's
// alone), handoff_other.go 52 (the open with O_NOFOLLOW and O_DIRECTORY, the owner and mode read on
// the handle), binary.go 36 (compile's take and record, the count of builds and Binary's doc of the
// hand-off) and testkit.go 6 (kept's variable and isolate's handoff, set and put back). 10895 is 5.2%
// over v0.13.1's 10354.
//
// Raised by 251 to 11146, by measure, in the same release, for RerunKillAt, which kills a Rerun child
// and its process group at a marker line, by SIGKILL, while the child is unreaped: killat.go 167
// (RerunKillAt, ErrNotKilled and their doc, the marker's refusal, the line watch, the kill under its
// lock and the verdict), killat_unix.go 27 (the group, its kill and the read of SIGKILL),
// killat_linux.go 24 (waitid with WNOWAIT), killat_other.go 19 (the refusal off Linux and macOS,
// errors.ErrUnsupported), peak_darwin.go 9 (its waitid with WNOWAIT, now exitedUnreaped, shared) and
// rerun.go 5 (the kill's field and its three calls). 11146 is 7.6% over v0.13.1's 10354.
//
// Raised by 8 to 11154, by measure, in the same release: a BuildAt tree's unpack moved out of
// compile into unpackIn, its own function, so compile stays within the lint's bound (binary.go).
// 11154 is 7.7% over v0.13.1's 10354.
//
// Raised by 3 to 11157, by measure, in the same release: RerunPeak's contract says that on Linux a
// child's figure is at least its parent's peak at the child's start (rerun.go). 11157 is 7.8% over
// v0.13.1's 10354.
//
// Raised by 46 to 11203, by measure, in the same release, for go-testkit#90, WriteProgram, Install's
// program write under syscall.ForkLock for a test's own program, and for Modes' skip reason naming the
// systems the test is measured on: binary.go 42 (WriteProgram, writeProgram, their doc and the import
// of io/fs) and modes.go 4 (NoModes' doc of the list it ends with). 11203 is 8.2% over v0.13.1's
// 10354.
//
// Raised by 165 to 11368, by measure, for RerunPeaks' figure on Linux as the
// child's own peak, not its parent's that exec carries into the wait's rusage: peak_linux.go 129 (the
// file a child reports into, its read, and the child's report of its VmHWM and its waited children's
// peak from Main), peak_notlinux.go 11 (none of that off Linux), rerun.go 23 (the ask before the start,
// the report's read after the reap, and RerunPeak's, RerunPeaks' and RerunViaPeaks' docs of it) and
// testkit.go 2 (Main's report once its tests have run). 11368 is 1.5% over v0.14.0's 11203.
//
// Raised by 38 to 11406, by measure, for NoNetwork's maps of the caller's ids as themselves on Linux:
// nonetwork_linux.go 35 (CAP_NET_ADMIN as the root's ambient capability, rootIDs, which knows the root
// by the caller's ids and that capability, and holdsNetAdmin, its capget read) and nonetwork.go 3
// (NoNetwork's doc of the maps). 11406 is 0.3% over v0.14.1's 11368.
//
// Raised by 390 to 11796, by measure, for the tree a started program and a Rerun child lead, which
// every end of theirs ends: tree_windows.go 168 (the Job Object that kills on close, its child started
// suspended and put in it before its first thread runs, and kernel32's declarations, copied from
// contain's), tree_unix.go 116 (the process group, its kill while the child is unreaped, and the
// reaper that kills it when the test process dies), tree_linux.go 18 (Pdeathsig and the thread held
// for it), tree_other.go 19, tree_darwin.go 7 and tree_notlinux.go 6 (none of that elsewhere),
// start.go 42 (Start and its wait on the one thread, and Kill's and Start's docs of the tree),
// rerun.go 20 (the tree around the child's start and wait, and Rerun's doc of it) and killat 6 fewer
// (ownTree, which every start now does). 11796 is 3.4% over v0.14.2's 11406.
//
// Raised by 15 to 11811, by measure, for the Kill that meets the Job's close on Windows:
// tree_windows.go 13 (the lock over the Job's handle, and end, which does nothing once it is closed)
// and start.go 2 (Start's doc of the window on macOS before the reaper reads the group). 11811 is 3.6%
// over v0.14.2's 11406.
//
// Raised by 859 to 12670, by measure, for the gate module, a module of its own: the steps go-shell,
// go-run and go-console each kept a copy of, moved here as one, so each library's copy goes when it
// takes gate. budget.go 383 (the budget step, Hold, the host's two spellings and hatch's arguments),
// run.go 226 (Run, the kept streams and the child helpers), contract.go 119 (the contract step and
// lost, in process where go-shell and go-console ran internal/contract/removed), size.go 64 (the
// size step and lines), secrets.go 37 and doc.go 30; gate/internal/config, under internal/, counts
// none. The root, contain and taskfile have not changed. 12670 is 11.1% over v0.14.2's 11406.
//
// Raised by 12 to 12682, by measure, for doc lines alone: canary (4), sizecap (2), census (1),
// cmd/census (2) and gate (3) each say what they are built on, what they add and what the caller
// configures. 12682 is 11.2% over v0.14.2's 11406.
//
// Raised by 152 to 12834, by measure, for a program on disk started as a tree that ends with its test:
// start.go 79 (StartFor, its end from the timeout and the test's deadline, its cleanup's failure when
// the tree was not ended, and their doc, and Start's doc of the tree a program that ends by itself
// ends), binary.go 36 (Program, its refusals, X's and Trimpath's of a Program, and resolve's path),
// tree_unix.go 11 (the group's kill as a Start child exits, while it is unreaped) and tree_windows.go
// 26 (the handle on the child, held so its Job is ended as it exits, before its Wait). 12834 is 1.2%
// over v0.15.0's 12682.
//
// Raised by 108 to 12942, by measure, for a signal by number sent only to a pid that was checked:
// killat_unix.go 25 (signalPid, its refusal, and killGroup by it, the pid checked before it is
// negated), tree_unix.go 8 (the reaper's script, which checks the group it read before its kill, and
// started, which gives it none killGroup would refuse), and contain 75, whose reap_linux.go is 81 (its
// own signalPid, and the tests' process, one lock over each signal to it and each reap) and whose
// contain_linux.go loses 6. 12942 is 0.8% over v0.16.0's 12834.
//
// Raised by 29 to 12971, by measure, for ShortEnv, the environment for a child that makes a Unix socket:
// shortdir.go 15 (ShortEnv with its doc, 13, and ShortDir's doc saying that Clean drops its folder, 2),
// shortdir_other.go 8 (shortTemp, the TMPDIR it gives off Windows), shortdir_windows.go 4 (shortTemp,
// none there) and testkit.go 2 (Clean's doc of the same drop). 12971 is 1.1% over v0.16.0's 12834.
//
// Raised by 54 to 13025, by measure, for Main's refusal of a start by a link SelfOnPath made, which ran
// the package's tests again, without an end where a test made the start: selfonpath.go 50 (linkedStart
// with its doc, 23, linksSelf, 17, SelfOnPath's doc of the branch in TestMain, 6, the folder's name, 3,
// and an import) and testkit.go 4 (Main's call of it, 3, and Main's doc). 13025 is 1.5% over v0.16.0's
// 12834.
//
// Raised by 88 to 13113, by measure, for the methods census follows in os through a struct field of
// another package's type, twelve names a consumer's own copy found and census did not, so that copy can
// go: decls.go 86 (the fields a file declares and the methods called on them, 35, viaField and marked, the
// lookup of a method in the field's package, 32, the constants, one naming os with its reason, 9, and
// the join of the fields and the docs, 10) and census.go 2, the package doc of what is followed and what
// is not. 13113 is 0.7% over v0.17.0's 13025.
//
// Raised by 632 to 13745, by measure, for OutsideJobs, which runs a test in a process no Windows Job
// Object holds: outsidejobs_windows.go 546 (the two pipes, the helper WMI starts, the second process it
// runs, and the refusals), outsidejobs.go 45 (OutsideJobs with its doc, 37, and the helper's word),
// outsidejobs_other.go 20 (its failure off Windows), testkit.go 11 (Main's calls, 9, and Main's doc) and
// hold_windows.go 10 (createPipe, HoldRead's own call, now both's). 13745 is 4.8% over v0.18.0's 13113.
//
// Raised by 1 to 13746, by measure, for the package doc's sentence that sends a program's own code to
// go-proc.
//
// Raised by 241 to 13987, by measure, for ChildEnv, a child's folders by role, which each consumer that
// starts its program kept a table of its own for, and which on Windows five roles share: childenv.go's
// imports 12, Role with the table of what names it on each system 28, Env 11, ChildEnv with its example of
// two machines and the folders it starts from 48, what tells a role and a shared folder 15, Set with
// its refusals 43, Dir, IsSet and Getenv 38, and Environ with the variables it writes 46. 13987 is 6.7%
// over v0.18.0's 13113.
//
// Raised by 101 to 14088, by measure, for the removal of the run's own folder on Windows, tried again
// where a file in it is still held: removeagain.go 64 (the waits, the tries and the two lines it says),
// removeagain_windows.go 20 (the refusals another process can end), removeagain_other.go 7 (none, off
// Windows) and testkit.go 10 (Main's doc, 3, removeOwn's, 2, its call for a folder that does not open, 3,
// and the option's field, 2). 14088 is 7.4% over v0.18.0's 13113.
//
// Raised by 435 to 14523, by measure, for Shards, which runs the tests of a package that cannot be
// parallel in several processes under one timeout, and which consumers kept copies of: shards.go 429 (its
// imports, variables and lines 47, Shards with its doc 33, Run and the order of its refusals 45, the count
// and what tells a process testkit started 40, the flags that keep a run in one process 33, a child's own
// Run 16, a run's arguments and deadline 49, one child as a tree with its cap 40, the names and their
// parts 43, the children's turns and verdict 58, what a child said 25), outsidejobs.go and
// outsidejobs_windows.go 6 (OutsideJobs' second process told by its arguments on every system), testkit.go
// 3 (Main's doc and the environment it hands Shards) and doc.go 1, less the 4 of contain's marker, which
// shards.go has from nonetwork_linux.go. 14523 is 3.1% over v0.19.1's 14088.
//
// Raised by 71 to 14594, by measure, for SetTemp, which sets every temp name of a test (settemp.go,
// 24), and for Link's look at the end of a test for a folder made after its link (link.go, 47). 14594
// is 0.5% over 14523.
//
// Raised by 12 to 14606, by measure, for TempDir, a temp folder with NoOpenFiles on it (openfiles.go,
// 11), and a line of Link's doc (link.go, 1). 14606 is 0.6% over v0.20.0's 14523.
//
// Raised by 55 to 14661, by measure, for HardLink, which plants a hard link or skips (link.go, 44), and
// SystemTemp, the temp folder's path without a separator at its end (settemp.go, 11). 14661 is 1.0%
// over v0.20.0's 14523.
//
// Raised by 71 to 14732, by measure, for TempDir's one look a test, at the place testing removes the
// folders (openfiles.go, 71): TempDir's doc and body, ownDir for the folders testkit makes for itself,
// and the list of looks. 14732 is 1.4% over v0.20.0's 14523.
const Ceiling = 14732

// Count is one module's size: its folder from the repository's top, "." for the root module, and
// its lines.
type Count struct {
	Module string
	Lines  int
}

// errNoModule is the refusal of a tree with no go.mod at its top.
var errNoModule = errors.New("measure: the repository's top holds no go.mod, so it is not a module")

// Size counts the non-test Go lines of each module in fsys the way `wc -l` of their files does, one
// per newline. A module is a folder holding a go.mod, the top first. A file counts to the nearest
// module above it, and only if it is a .go file not named _test.go, outside its module's internal/,
// testdata and any folder whose name starts with a dot or an underscore. The counts are the root's
// first and then the others by folder.
func Size(fsys fs.FS) ([]Count, error) {
	if _, err := fs.Stat(fsys, "go.mod"); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errNoModule
		}
		return nil, err
	}
	lines := map[string]int{".": 0}
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return dir(fsys, name, lines)
		}
		if !source(name) {
			return nil
		}
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		lines[module(path.Dir(name), lines)] += bytes.Count(b, []byte("\n"))
		return nil
	})
	if err != nil {
		return nil, err
	}
	counts := make([]Count, 0, len(lines))
	for m, n := range lines {
		counts = append(counts, Count{Module: m, Lines: n})
	}
	slices.SortFunc(counts, func(a, b Count) int { return strings.Compare(a.Module, b.Module) })
	return counts, nil
}

// dir enters the folder name, or skips it where it holds no package of a module's surface, and adds
// it to lines where it holds a go.mod of its own.
func dir(fsys fs.FS, name string, lines map[string]int) error {
	if name == "." {
		return nil
	}
	base := path.Base(name)
	if base == "testdata" || strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_") {
		return fs.SkipDir
	}
	if _, err := fs.Stat(fsys, name+"/go.mod"); err == nil {
		lines[name] = 0
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if m := module(path.Dir(name), lines); name == path.Join(m, "internal") {
		return fs.SkipDir
	}
	return nil
}

// module is the module the folder name is in: the nearest folder at or above it that lines holds.
func module(name string, lines map[string]int) string {
	for {
		if _, ok := lines[name]; ok || name == "." {
			return name
		}
		name = path.Dir(name)
	}
}

// source says whether the file name is a Go file a build of the package reads.
func source(name string) bool {
	base := path.Base(name)
	return strings.HasSuffix(base, ".go") && !strings.HasSuffix(base, "_test.go") &&
		!strings.HasPrefix(base, ".") && !strings.HasPrefix(base, "_")
}
