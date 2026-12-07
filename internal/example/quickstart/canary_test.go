package quickstart_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-testkit/canary"
)

// signIn stands in for your code, which must keep the token out of its log and its errors.
func signIn(dir, token string) error {
	line := fmt.Sprintf("signing in with a token of %d bytes\n", len(token))
	if err := os.WriteFile(filepath.Join(dir, "app.log"), []byte(line), 0o600); err != nil {
		return fmt.Errorf("writing the log: %w", err)
	}
	return errors.New("sign-in failed")
}

// The token reaches no file under the app's folder, and not the error it returns.
func TestTheTokenStaysOutOfTheLogAndTheError(t *testing.T) {
	t.Parallel()
	secrets := canary.New(t, "token")
	dir := t.TempDir()
	err := signIn(dir, secrets.Get("token"))
	secrets.Files(dir)
	secrets.Value("signIn's error", err)
}
