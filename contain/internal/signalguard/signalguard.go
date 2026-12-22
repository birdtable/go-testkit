// Package signalguard keeps a test binary of testkit's from starting a test while a file of its module
// may send a signal to a number nothing checked: a kill of -1 reaches every process the caller may
// signal, one of 0 the caller's own group, and one of 1 init. Each TestMain calls Check first.
//
// contain is a module of its own and holds this package a second time, byte for byte, as it requires a
// version of the root that has none.
package signalguard

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// module is the root module's path; contain's begins with it, as its folder is in the root's.
const module = "github.com/birdtable/go-testkit"

// errStray is Check's refusal.
var errStray = errors.New("no test was started, as a signal may go to a pid nothing checked")

// Check is nil when every kill by number in the module of the folder the process runs in, and in each
// module nested in it, goes by a checked send, as stray reads them, or an error that names each that
// does not. It is an error too when the module's files cannot be read or judged. It reads the source
// and runs none of it.
func Check() error {
	dir, err := filepath.Abs(".")
	if err != nil {
		return fmt.Errorf("%w: %w", errStray, err)
	}
	top, name, err := moduleOf(dir)
	if err != nil {
		return fmt.Errorf("%w: %w", errStray, err)
	}
	bad, err := stray(os.DirFS(top), name)
	if err != nil {
		return fmt.Errorf("%w: %w", errStray, err)
	}
	if len(bad) > 0 {
		return fmt.Errorf("%w:\n%s", errStray, strings.Join(bad, "\n"))
	}
	return nil
}

// moduleOf is the folder of the nearest go.mod at dir or above it, and the module that file names. A
// module that is not testkit's or one nested in it is an error, as its senders are not known here.
func moduleOf(dir string) (top, name string, err error) {
	for {
		b, err := os.ReadFile(filepath.Join(dir, "go.mod")) //nolint:gosec // G304: the go.mod of the module whose test runs
		if err == nil {
			for line := range strings.Lines(string(b)) {
				name, found := strings.CutPrefix(strings.TrimSpace(line), "module ")
				if found && (name == module || strings.HasPrefix(name, module+"/")) {
					return dir, name, nil
				}
			}
			return "", "", fmt.Errorf("the go.mod in %s names no module of testkit's", dir)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", "", fmt.Errorf("finding the module's source: %w", err)
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", "", errors.New("the test runs in no module, so its source is not known")
		}
		dir = up
	}
}

// stray is each place in the Go files under files, the folder of the module name, that breaks the one
// rule, and each file it cannot judge. The rule: a kill of package syscall or golang.org/x/sys/unix,
// or the number of such a system call, is named only as the first argument of a checked send
// (checkedSends), called or as a value, in a test file or not, whatever system or tag the file builds
// for. An os.Process's Kill and Signal are not read: os sends nothing for a pid of -1 or 0, nor once
// the process was waited for, and each row of testkit's that finds a process by a number it read refuses
// one below 2 as it reads it (readPid). Nor is a script: the root's reaperScript, which kills by number
// in shell, is held by TestTheReaperKillsNoGroupItCannotHaveBeenGiven. Dot folders are left out. No Go
// file is an error.
func stray(files fs.FS, name string) ([]string, error) {
	var bad []string
	read := 0
	err := fs.WalkDir(files, ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && p != "." && strings.HasPrefix(d.Name(), "."):
			return fs.SkipDir
		case d.IsDir() || !strings.HasSuffix(p, ".go"):
			return nil
		}
		text, err := fs.ReadFile(files, p)
		if err != nil {
			return fmt.Errorf("reading a Go file of the module: %w", err)
		}
		read++
		bad = append(bad, killsIn(path.Join(name, p), text)...)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("the module's source could not be read: %w", err)
	}
	if read == 0 {
		return nil, errors.New("the module's folder holds no Go file")
	}
	return bad, nil
}

// checkedSends is the functions of the file whose path, its module's and its own, is file, that take a
// kill as their first argument and send by it only to a pid they checked.
func checkedSends(file string) []string {
	switch file {
	case module + "/killat_unix.go":
		return []string{"killGroupBy"}
	case module + "/contain/contain_linux.go":
		return []string{"signal"}
	}
	return nil
}

// killsIn is stray of the one file, by its path and its text.
func killsIn(file string, text []byte) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, text, parser.SkipObjectResolution)
	if err != nil {
		return []string{fmt.Sprintf("%s does not parse, so its signals are not known: %v", file, err)}
	}
	packages, bad := killPackages(fset, f)
	given := map[ast.Expr]bool{} // the first argument of each call of a checked send
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if len(n.Args) > 0 && slices.Contains(checkedSends(file), called(n)) {
				given[n.Args[0]] = true
			}
		case *ast.SelectorExpr:
			if x, ok := ast.Unparen(n.X).(*ast.Ident); ok && packages[x.Name] && isKill(n.Sel.Name) && !given[n] {
				bad = append(bad, fmt.Sprintf("%s: %s.%s outside a checked send", fset.Position(n.Pos()), x.Name, n.Sel.Name))
			}
		}
		return true
	})
	return bad
}

// killPackages is the names f gives the packages that hold a kill, and why it cannot be judged where it
// imports one with a dot, which leaves its kills no package to be found by.
func killPackages(fset *token.FileSet, f *ast.File) (names map[string]bool, bad []string) {
	names = map[string]bool{}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		switch {
		case err != nil:
			bad = append(bad, fmt.Sprintf("%s: an import that cannot be read: %v", fset.Position(imp.Pos()), err))
		case p != "syscall" && p != "golang.org/x/sys/unix":
		case imp.Name == nil:
			names[path.Base(p)] = true
		case imp.Name.Name == ".":
			bad = append(bad, fmt.Sprintf("%s: %s imported with a dot, so its kills are not known", fset.Position(imp.Pos()), p))
		default:
			names[imp.Name.Name] = true
		}
	}
	return names, bad
}

// called is the name of the function or method call calls, "" when it has none.
func called(call *ast.CallExpr) string {
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

// isKill is whether name, in package syscall or unix, sends a signal to a process by a number or a
// pidfd, or is the number of a system call that does. It goes by the package's own names, so a system
// call by a literal number, or by a constant the file declares, is not seen; no file of testkit's sends
// a signal by one.
func isKill(name string) bool {
	switch name {
	case "Kill", "Killpg", "Tkill", "Tgkill", "PidfdSendSignal",
		"SYS_KILL", "SYS_KILLPG", "SYS_TKILL", "SYS_TGKILL", "SYS_PIDFD_SEND_SIGNAL",
		"SYS_RT_SIGQUEUEINFO", "SYS_RT_TGSIGQUEUEINFO":
		return true
	}
	return false
}
