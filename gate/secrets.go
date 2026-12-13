package gate

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// SecretsGuard is the step a secrets scan of history runs after, which takes no arguments: gitleaks
// passes, having scanned 0 commits, where git reads no history, so the step asks git first, by its
// own answers, and is red, saying why, where the tree has no history of its own: no repository git
// reads, a repository that is a folder above the tree, or one with no commit.
func SecretsGuard() Step {
	return secretsGuard
}

func secretsGuard(ctx context.Context, args []string, _, stderr io.Writer) error {
	if err := NoArgs("secrets-guard", args, stderr); err != nil {
		return err
	}
	why := ""
	top, err := Git(ctx, "rev-parse", "--show-cdup")
	switch {
	case err != nil:
		why = "git reads no repository here (no .git, or one it may not read)"
	case strings.TrimSpace(top) != "":
		why = "the repository git reads is a folder above this tree, not the tree's own"
	default:
		if _, err := Git(ctx, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil {
			why = "the repository has no commit"
		}
	}
	if why != "" {
		fmt.Fprintf(stderr, "secrets: no history to scan: %s, and gitleaks would pass having scanned 0 commits\n", why)
		return ErrRed
	}
	return nil
}
