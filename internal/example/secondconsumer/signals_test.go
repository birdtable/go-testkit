package secondconsumer_test

import "github.com/birdtable/go-testkit/internal/signalguard"

// init asks before TestMain, which is as a consumer writes it and so names nothing of testkit's internal/.
func init() { //nolint:gochecknoinits // it runs before any test, whatever -run says, and leaves the example's TestMain as written
	if err := signalguard.Check(); err != nil {
		panic(err)
	}
}
