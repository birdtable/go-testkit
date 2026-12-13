package gate

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Size is the size step: size <ceiling> prints the count of the module's non-test Go lines, one per
// newline as `wc -l` counts them, and is red above the ceiling, a whole number. The files are every
// *.go file git lists, tracked or not and not ignored, that is not a *_test.go, outside tools/, which
// holds tool pins and the gate's own program, and outside each of exclude, a path from the top with
// slashes, as ui/testdata.
func Size(exclude ...string) Step {
	spec := []string{"*.go", ":(exclude,glob)**/*_test.go", ":(exclude)tools"}
	for _, e := range exclude {
		spec = append(spec, ":(exclude)"+e)
	}
	return func(ctx context.Context, args []string, stdout, stderr io.Writer) error {
		if len(args) != 1 || !(args[0] == "0" || wholeNumber(args[0])) {
			fmt.Fprintf(stderr, "gate: size takes the ceiling, a whole number, and was given %q\n", args)
			return ErrUsage
		}
		limit, err := strconv.Atoi(args[0])
		if err != nil {
			fmt.Fprintf(stderr, "gate: size's ceiling %s: %v\n", args[0], err)
			return ErrUsage
		}
		list, err := Git(ctx, append([]string{"ls-files", "-z", "--cached", "--others", "--exclude-standard", "--"}, spec...)...)
		if err != nil {
			return err
		}
		n := 0
		for name := range strings.SplitSeq(list, "\x00") {
			if name == "" {
				continue
			}
			b, err := os.ReadFile(filepath.FromSlash(name))
			if err != nil {
				return err
			}
			n += bytes.Count(b, []byte("\n"))
		}
		fmt.Fprintln(stdout, n)
		if n > limit {
			fmt.Fprintf(stderr, "size %d is over the ceiling of %d\n", n, limit)
			return ErrRed
		}
		return nil
	}
}
