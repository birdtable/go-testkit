// Package config is where gate reads its environment (cli.config.3): one name, which decides
// whether a tier is held to a budget at all.
package config

import "os"

// Hosted is whether the gate runs on a hosted CI runner, where GitHub Actions sets GITHUB_ACTIONS:
// a hosted runner's time is not a budget's to hold.
func Hosted() bool {
	return os.Getenv("GITHUB_ACTIONS") != ""
}
