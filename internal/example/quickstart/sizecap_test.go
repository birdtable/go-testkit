package quickstart_test

import (
	"errors"
	"io"
	"testing"

	"github.com/birdtable/go-testkit/sizecap"
)

// A parse capped at 64 KiB takes exactly 64 KiB, and rejects a byte more with its own error.
func TestTheParseTakesItsCapAndRejectsAByteMore(t *testing.T) {
	t.Parallel()
	const maxSize = 64 << 10
	errTooBig := errors.New("input over 64 KiB")
	parse := func(r io.Reader) error { // your parser
		b, err := io.ReadAll(io.LimitReader(r, maxSize+1))
		if err != nil {
			return err
		}
		if len(b) > maxSize {
			return errTooBig
		}
		return nil
	}
	sizecap.Prove(t, maxSize, errTooBig, parse)
}
