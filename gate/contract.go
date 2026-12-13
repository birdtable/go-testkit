package gate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

// Contract is the contract step, which takes no arguments: it holds api/contract.txt to the last v
// tag's, tags on HEAD itself aside, so a tagged commit is held to the tag before it. A line the
// tag's index had and the tree's lacks is red unless api/breaks/<tag>.contract.txt lists it. Only
// git's own answers that no tag is there, and a tag whose tree has no index, pass, with a line that
// says so; any other failure of git is red, and a shallow clone is red, as its last tag may be one it
// never fetched. The comparison is the one internal/contract/removed made in go-shell and
// go-console, run here, so a caller needs no command of its own for it.
func Contract() Step {
	return contractStep
}

func contractStep(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if err := NoArgs("contract", args, stderr); err != nil {
		return err
	}
	shallow, err := Git(ctx, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return err
	}
	if strings.TrimSpace(shallow) != "false" {
		fmt.Fprintln(stderr, "contract: the clone is shallow, so its last tag may be one it never fetched")
		return ErrRed
	}
	base, err := lastTag(ctx)
	if err != nil {
		return err
	}
	if base == "" {
		fmt.Fprintln(stdout, "contract: no earlier tag, so no line can have been taken back")
		return nil
	}
	listed, err := Git(ctx, "ls-tree", "--name-only", base, "--", "api/contract.txt")
	if err != nil {
		return err
	}
	if strings.TrimSpace(listed) == "" {
		fmt.Fprintf(stdout, "contract: %s has no api/contract.txt, so no line can have been taken back\n", base)
		return nil
	}
	old, err := Git(ctx, "show", base+":api/contract.txt")
	if err != nil {
		return err
	}
	api, err := os.OpenRoot("api")
	if err != nil {
		return fmt.Errorf("opening api: %w", err)
	}
	defer closeRoot(api, stderr)
	cur, err := api.ReadFile("contract.txt")
	if err != nil {
		return fmt.Errorf("reading the contract: %w", err)
	}
	declared, err := api.ReadFile("breaks/" + base + ".contract.txt")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("reading the declared breaks: %w", err)
	}
	bad := lost(old, string(cur), string(declared))
	for _, l := range bad {
		fmt.Fprintf(stderr, "api: api/contract.txt lost a line since %s, and api/breaks/%s.contract.txt does not list it: %s\n", base, base, l)
	}
	if len(bad) > 0 {
		return ErrRed
	}
	fmt.Fprintf(stdout, "contract: no line of %s's index is gone unlisted\n", base)
	return nil
}

// lost is each line of old that cur lacks and declared does not list. A line ends at \n, and a \r
// before it is part of the line, as internal/contract/removed read it.
func lost(old, cur, declared string) []string {
	var out []string
	kept := strings.Split(cur, "\n")
	listed := strings.Split(declared, "\n")
	for l := range strings.SplitSeq(old, "\n") {
		if l == "" || slices.Contains(kept, l) || slices.Contains(listed, l) {
			continue
		}
		out = append(out, l)
	}
	return out
}

// lastTag is the nearest v tag behind HEAD that is not on HEAD itself, or "" where git answers that
// there is none.
func lastTag(ctx context.Context) (string, error) {
	here, err := Git(ctx, "tag", "--list", "--points-at", "HEAD", "v*")
	if err != nil {
		return "", err
	}
	describe := []string{"describe", "--tags", "--abbrev=0", "--match", "v*"}
	for tag := range strings.FieldsSeq(here) {
		describe = append(describe, "--exclude", tag)
	}
	base, err := Git(ctx, describe...)
	if err != nil {
		if strings.Contains(err.Error(), "No names found") || strings.Contains(err.Error(), "No tags can describe") {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(base), nil
}

// closeRoot closes a folder the step opened, and says so if it cannot.
func closeRoot(r *os.Root, stderr io.Writer) {
	if err := r.Close(); err != nil {
		fmt.Fprintf(stderr, "gate: a step left a folder open: %v\n", err)
	}
}
