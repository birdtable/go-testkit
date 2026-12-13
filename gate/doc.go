// Package gate is the Go a repository's Taskfile.yml calls in place of shell: the steps of its
// tiers that had pipes, awk, loops or a scratch folder, made and proved once for every birdtable
// library. A repository keeps a thin command of its own, tools/gate, whose main hands Main its steps
// by name, these and its own:
//
//	func main() {
//		gate.Main(map[string]gate.Step{
//			"budget":        gate.Budget{}.Step(),
//			"contract":      gate.Contract(),
//			"size":          gate.Size("ui/testdata"),
//			"secrets-guard": gate.SecretsGuard(),
//			"layers":        layersStep, // the repository's own
//		})
//	}
//
// and its Taskfile.yml runs it from the top as `go -C tools/gate run . -top {{.ROOT_DIR}} <step>`.
// A step's exit is 0 when it holds, 1 when it does not or could not finish, or when a line it wrote
// was not written, and 2 for arguments it does not take (Run).
//
// The steps it gives are Budget's, which times a tier and holds it to budgets.yaml by hatch;
// Contract, which holds api/contract.txt to the last tag's; Size, the count of the module's non-test
// Go lines under a ceiling; and SecretsGuard, which is red where a secrets scan of history would
// scan none. Command, Tool, Git, Together and Report are the helpers a repository's own steps run
// children with.
//
// Experimental: before v1 any name may change.
package gate
