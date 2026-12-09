//go:build !windows

package workflows

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// workflow is the test workflow, from this package's folder.
const workflow = "../../.github/workflows/test.yml"

// bash is the shell Actions runs a bash step's script in; the test gives it the options Actions does.
const bash = "/bin/bash"

// scopeScript returns the script of the scope job's diff step in test.yml, with the step's own
// indent taken off, and fails t when the job, the step or its script is not there as one block.
func scopeScript(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(workflow)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	job := slices.Index(lines, "  scope:")
	if job < 0 {
		t.Fatalf("%s has no scope job", workflow)
	}
	step := -1
	for i := job + 1; i < len(lines) && (lines[i] == "" || strings.HasPrefix(lines[i], "   ")); i++ {
		if lines[i] == "      - id: diff" {
			step = i
			break
		}
	}
	if step < 0 {
		t.Fatalf("%s's scope job has no step with id diff", workflow)
	}
	run := -1
	for i := step + 1; i < len(lines) && strings.HasPrefix(lines[i], "        "); i++ {
		if lines[i] == "        run: |" {
			run = i
			break
		}
	}
	if run < 0 {
		t.Fatalf("%s's scope diff step has no run: | block", workflow)
	}
	const indent = "          "
	var script []string
	for _, l := range lines[run+1:] {
		if l != "" && !strings.HasPrefix(l, indent) {
			break
		}
		script = append(script, strings.TrimPrefix(l, indent))
	}
	if len(script) == 0 {
		t.Fatalf("%s's scope diff step has an empty script", workflow)
	}
	return strings.Join(script, "\n") + "\n"
}

// git runs git with args in repo under env, and fails t unless it exits 0.
func git(t *testing.T, repo string, env []string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), testkit.GitPath(t), args...) //nolint:gosec // G204: git, with the test's own arguments
	cmd.Dir, cmd.Env = repo, env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
}

// write writes each file of files, a path beneath repo to its text, making its folders.
func write(t *testing.T, repo string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestScopeSkipsTheJobsOnlyForAChangeOfNoCode runs scope's diff step as a pull request's run does,
// against the merge commit's first parent, for each row's change, and wants its code output: false,
// which skips every other job, for a change to the changelog and images alone, the marks in
// docs/mark/ among them, and true for any other. An image in a testdata/ folder is code, since a
// test reads it, and so is a doc's text, a .md among them, and any file in docs/mark/ but an image. A code file renamed into .changes/ is a change to that code, which git's rename detection,
// on by default, would print by its new name alone, so the step reads the diff with --no-renames. A
// list of names past what a pipe holds is read whole: a grep -q reading a pipe ends at its first
// match, its writer then ends on SIGPIPE, and pipefail makes that the pipeline's failure, which a !
// read as no code. A name git would quote, with a byte past ASCII or a quote, is read as it is (-z).
// A diff that fails runs the jobs.
//
// What it costs when this fails: a pull request that changes code skips every job, test and checks
// among them, and verdict passes it, so main takes code no run proved.
func TestScopeSkipsTheJobsOnlyForAChangeOfNoCode(t *testing.T) {
	t.Parallel()
	script := scopeScript(t)
	// The same text in every file, so git finds each move a rename.
	const text = "package x\n\n// one line of text long enough for git to call a moved copy of it a rename\n"
	base := map[string]string{
		"CHANGELOG.md":             "# Changelog\n",
		".changes/unreleased/a.md": text,
		"run.go":                   text,
	}
	for _, c := range []struct {
		name   string
		change func(t *testing.T, repo string, env []string)
		// first makes the change the repository's first commit, which has no parent to diff against.
		first bool
		code  string
	}{
		{
			name: "the changelog alone",
			change: func(t *testing.T, repo string, env []string) {
				t.Helper()
				write(t, repo, map[string]string{"CHANGELOG.md": "# Changelog\n\nmore\n"})
				git(t, repo, env, "mv", ".changes/unreleased/a.md", ".changes/unreleased/b.md")
			},
			code: "false",
		},
		{
			name: "the changelog alone, by a name git quotes",
			change: func(t *testing.T, repo string, _ []string) {
				t.Helper()
				write(t, repo, map[string]string{`.changes/unreleased/café "q".md`: "more\n"})
			},
			code: "false",
		},
		{
			name: "images alone, and the marks",
			change: func(t *testing.T, repo string, _ []string) {
				t.Helper()
				write(t, repo, map[string]string{
					"docs/mark/go-testkit-small.svg": "<svg/>\n",
					"a.png":                          "png\n",
					"docs/b.jpg":                     "jpg\n",
					"img/c.jpeg":                     "jpeg\n",
					"img/d.gif":                      "gif\n",
					"img/e.webp":                     "webp\n",
					"CHANGELOG.md":                   "# Changelog\n\nmore\n",
				})
			},
			code: "false",
		},
		{
			name: "an image in a package's testdata/",
			change: func(t *testing.T, repo string, _ []string) {
				t.Helper()
				write(t, repo, map[string]string{"pkg/testdata/a.png": "png\n", "a.svg": "<svg/>\n"})
			},
			code: "true",
		},
		{
			name: "an image in the root's testdata/",
			change: func(t *testing.T, repo string, _ []string) {
				t.Helper()
				write(t, repo, map[string]string{"testdata/a.svg": "<svg/>\n"})
			},
			code: "true",
		},
		{
			name: "a file in docs/mark/ that is not an image",
			change: func(t *testing.T, repo string, _ []string) {
				t.Helper()
				write(t, repo, map[string]string{"docs/mark/x.go": text, "docs/mark/README": "the marks\n"})
			},
			code: "true",
		},
		{
			name: "a doc's text beside the marks",
			change: func(t *testing.T, repo string, _ []string) {
				t.Helper()
				write(t, repo, map[string]string{"docs/guide.md": "# Guide\n", "docs/mark/a.svg": "<svg/>\n"})
			},
			code: "true",
		},
		{
			name: "a Go file whose name holds an image's",
			change: func(t *testing.T, repo string, _ []string) {
				t.Helper()
				write(t, repo, map[string]string{"logo.svg.go": text, "logo.svg": "<svg/>\n"})
			},
			code: "true",
		},
		{
			name: "a code file renamed into .changes/",
			change: func(t *testing.T, repo string, env []string) {
				t.Helper()
				git(t, repo, env, "mv", "run.go", ".changes/unreleased/run.go")
			},
			code: "true",
		},
		{
			name: "code files whose names come to 1 MiB",
			change: func(t *testing.T, repo string, _ []string) {
				t.Helper()
				dir := "src/" + strings.Repeat("a", 210) + "/" + strings.Repeat("b", 208)
				files := map[string]string{}
				for i := range 2500 {
					files[fmt.Sprintf("%s/f%04d.go", dir, i)] = text
				}
				write(t, repo, files)
			},
			code: "true",
		},
		{
			name: "a code file by a name git quotes",
			change: func(t *testing.T, repo string, _ []string) {
				t.Helper()
				write(t, repo, map[string]string{`café "q".go`: text})
			},
			code: "true",
		},
		{
			name: "a code file changed",
			change: func(t *testing.T, repo string, _ []string) {
				t.Helper()
				write(t, repo, map[string]string{"run.go": text + "// more\n"})
			},
			code: "true",
		},
		{
			name:   "a diff that fails, with no parent",
			change: func(*testing.T, string, []string) {},
			first:  true,
			code:   "true",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			env := append(testkit.Clean(os.Environ()),
				"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
				"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
				"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
			git(t, repo, env, "init", "-q", repo)
			write(t, repo, base)
			if !c.first {
				git(t, repo, env, "add", ".")
				git(t, repo, env, "commit", "-q", "-m", "base")
			}
			c.change(t, repo, env)
			git(t, repo, env, "add", ".")
			git(t, repo, env, "commit", "-q", "-m", c.name)

			out := filepath.Join(t.TempDir(), "output")
			cmd := exec.CommandContext(t.Context(), bash, "--noprofile", "--norc", "-eo", "pipefail", "-c", script) //nolint:gosec // G204: the workflow's own step
			cmd.Dir = repo
			cmd.Env = append(env, "EVENT=pull_request", "GITHUB_OUTPUT="+out)
			var stdout, stderr strings.Builder
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("scope's diff step: %v: %s", err, stderr.String())
			}
			got, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			if want := "code=" + c.code + "\n"; string(got) != want {
				printed := stdout.String()
				if len(printed) > 300 {
					printed = printed[:300] + "..."
				}
				t.Errorf("%s: scope's diff step wrote %q, want %q; it printed %q", c.name, got, want, printed)
			}
		})
	}
}
