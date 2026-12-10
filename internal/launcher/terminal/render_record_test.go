package terminal

import (
	"bytes"
	"errors"
	"flag"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/textutil"
)

// update makes TestRenderGolden rewrite its golden files from the current output instead
// of comparing against them.
var update = flag.Bool("update", false, "rewrite the golden files from the current output") //nolint:gochecknoglobals // a test flag

// brandPlaceholder stands for the product name in the golden files, which keep it out.
const brandPlaceholder = "<brand.Name>"

// goldenHeader starts every golden file, so none of them starts with a #! line, which
// the repository guards would take for a script.
const goldenHeader = "# The script POSIXRenderer.Render writes for this case, after this header, with\n" +
	"# " + brandPlaceholder + " for the product name. Rewrite with\n" +
	"# go test ./internal/launcher/terminal -run TestRenderGolden -update\n\n"

// goldenFile returns the golden file for the test case called name: the name in lower
// case, with dashes for spaces, under testdata.
func goldenFile(name string) string {
	return filepath.Join("testdata", strings.ReplaceAll(strings.ToLower(name), " ", "-")+".golden")
}

// goldenText is a rendered script as its golden file holds it.
func goldenText(script []byte) string {
	return goldenHeader + strings.ReplaceAll(string(script), brand.Name, brandPlaceholder)
}

// followedRun is the release run the plan shows: magex bumping a patch version, followed
// by the app.
func followedRun() Script {
	return Script{
		Purpose: PurposeFollowedRun,
		Dir:     "/work/projects/sdk",
		Binary:  "/work/bin/magex",
		Args:    []string{"version:bump", "bump=patch", "branch=master", "push=true"},
		Env:     map[string]string{"MAGEX_NO_UPDATE_CHECK": "1"},
		Record: &Recording{
			Log:      "/data/script-runs/42.log",
			PIDFile:  "/data/script-runs/42.pid",
			ExitFile: "/data/script-runs/42.exit",
			LinkFile: "/data/script-runs/42.link",
		},
	}
}

// TestRenderGolden compares each case's script with its golden file under testdata.
// After a deliberate change to the renderer, rewrite them with
// go test ./internal/launcher/terminal -run TestRenderGolden -update, and review the diff.
func TestRenderGolden(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		script Script
	}{
		{name: "followed run", script: followedRun()},
		{
			name: "followed run with quoting",
			script: Script{
				Dir:    "/work/projects/it's a repo",
				Binary: "/work/bin/my tools/magex",
				Args:   []string{"version:bump", "message=it's two words", "$HOME", "#7"},
				Env:    map[string]string{"NO_COLOR": "1", "NOTE": "it's $HOME"},
				Unset:  []string{"GIT_DIR"},
				Record: &Recording{
					Log:      "/data/script runs/it's 7.log",
					PIDFile:  "/data/script runs/it's 7.pid",
					ExitFile: "/data/script runs/it's 7.exit",
					LinkFile: "/data/script runs/it's 7.link",
				},
			},
		},
		{
			name: "followed run without a link file",
			script: Script{
				Dir:    "/work/projects/sdk",
				Binary: "/work/bin/magex",
				Args:   []string{"lint"},
				Record: &Recording{
					Log:      "/data/script-runs/43.log",
					PIDFile:  "/data/script-runs/43.pid",
					ExitFile: "/data/script-runs/43.exit",
				},
			},
		},
		{
			name: "launch with quoting",
			script: Script{
				Dir:        "/work/projects/example repo",
				Binary:     "/work/bin/claude",
				Args:       []string{"--name=Review · it's #7", "--add-dir=/work/docs and notes", "--model", "opus"},
				Env:        map[string]string{"CLAUDE_CONFIG_DIR": "/work/home/.claude_work"},
				Unset:      []string{"OLD_VAR"},
				PromptFile: "/data/launch/pr-7-20260314T150926Z-0a0b0c0d.prompt.md",
			},
		},
		{
			name: "launch run once",
			script: Script{
				Dir:        "/work/projects/example repo",
				Binary:     "/work/bin/claude",
				Args:       []string{"--name=Review · it's #7", "--model", "opus"},
				Env:        map[string]string{"CLAUDE_CONFIG_DIR": "/work/home/.claude_work"},
				Unset:      []string{"OLD_VAR", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"},
				PromptFile: "/data/launch/pr-7-20260314T150926Z-0a0b0c0d.prompt.md",
				RunOnce: &RunOnce{
					Marker:      "/data/launch/pr-7-20260314T150926Z-0a0b0c0d.ran",
					Message:     "example-repo #7: this session was started by " + brand.Name + " and has ended. Resume it from " + brand.Name + ".",
					LateMessage: "This launch from " + brand.Name + " didn't start in time, so it was dropped.",
					Deadline:    time.Date(2026, 3, 14, 15, 10, 26, 0, time.UTC),
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			script := POSIXRenderer{}.Render(tt.script)
			got := goldenText(script)

			path := goldenFile(tt.name)
			if *update {
				require.NoError(t, os.WriteFile(path, []byte(got), 0o644)) //nolint:gosec // committed test data, world-readable
				require.NoError(t, os.Chmod(path, 0o644))                  //nolint:gosec // committed test data, world-readable
			}

			want, err := os.ReadFile(path) //nolint:gosec // a fixed case name under testdata
			require.NoError(t, err)
			assert.Equal(t, string(want), got)

			parsed := filepath.Join(t.TempDir(), "golden.command")
			require.NoError(t, os.WriteFile(parsed, script, 0o600))

			_, err = runSh(t, os.Environ(), "-n", parsed)
			require.NoError(t, err, "the script parses")
		})
	}
}

func TestRenderPurpose(t *testing.T) {
	t.Parallel()

	header := func(s Script) string {
		lines := strings.SplitN(string(POSIXRenderer{}.Render(s)), "\n", 3)
		require.Len(t, lines, 3)

		return lines[1]
	}

	launch := Script{Dir: "/work/d", Binary: "/work/claude", PromptFile: "/work/p"}
	assert.Equal(t, "# Generated by "+brand.Name+" to start a coding session. Safe to delete.", header(launch),
		"a launch keeps today's words")

	recorded := followedRun()
	recorded.Purpose = ""
	assert.Equal(t, "# Generated by "+brand.Name+" to run a command it follows. Safe to delete.", header(recorded),
		"a recorded script says so by default")

	launch.Purpose = "to open a shell in the clone"
	assert.Equal(t, "# Generated by "+brand.Name+" to open a shell in the clone. Safe to delete.", header(launch))

	launch.Purpose = "to stay a comment\ntouch /work/injected\r\x00"
	assert.Equal(t, "# Generated by "+brand.Name+" to stay a comment touch /work/injected  . Safe to delete.",
		header(launch), "a purpose never leaves its comment line")
}

// recordedRun is a recorded script in a fresh folder whose paths need quoting, with the
// files it records into.
type recordedRun struct {
	script Script
	dir    string
	log    string
	pid    string
	exit   string
	link   string
}

// newRecordedRun returns a recorded script that runs in a folder of root.
func newRecordedRun(t *testing.T) recordedRun {
	t.Helper()

	root := t.TempDir()
	dir := filepath.Join(root, "clone 'quoted' $x")
	runs := filepath.Join(root, "script runs")

	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.MkdirAll(runs, 0o700))

	r := recordedRun{
		dir:  dir,
		log:  filepath.Join(runs, "it's 7.log"),
		pid:  filepath.Join(runs, "it's 7.pid"),
		exit: filepath.Join(runs, "it's 7.exit"),
		link: filepath.Join(runs, "it's 7.link"),
	}
	r.script = Script{
		Dir:    dir,
		Binary: filepath.Join(root, "bin with space", "magex"),
		Args:   []string{"version:bump", "message=it's `id` $(id)", "", "two  spaces"},
		Env:    map[string]string{"EXTRA_VAR": "it's $HOME\nnext"},
		Unset:  []string{"OLD_VAR"},
		Record: &Recording{Log: r.log, PIDFile: r.pid, ExitFile: r.exit, LinkFile: r.link},
	}

	return r
}

// environWithout returns the test's environment with the variable name left out, as a
// shell outside Warp has it.
func environWithout(name string) []string {
	env := os.Environ()
	out := make([]string, 0, len(env))

	for _, kv := range env {
		if !strings.HasPrefix(kv, name+"=") {
			out = append(out, kv)
		}
	}

	return out
}

// runScript writes script to a file and runs it with /bin/sh, returning what it printed,
// the shell's PID, and its exit status.
func runScript(t *testing.T, script []byte, env []string) (stdout string, pid, status int) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "run.command")
	require.NoError(t, os.WriteFile(path, script, 0o600))

	cmd := exec.CommandContext(t.Context(), posixShell, path) //nolint:gosec // runs the test's own generated script
	cmd.Env = env

	var out, stderr bytes.Buffer

	cmd.Stdout, cmd.Stderr = &out, &stderr

	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr, "the shell ran and exited")
	}

	t.Logf("sh stderr: %s", stderr.String())

	return out.String(), cmd.Process.Pid, cmd.ProcessState.ExitCode()
}

// standInTool is a stand-in for script(1): a shell that prints its working directory,
// one variable, and every argument, each ended by a NUL byte, then exits with status.
func standInTool(status int) string {
	return textutil.ShellQuote(posixShell) + " -c " + textutil.ShellQuote(`printf 'cwd=%s\000' "$(pwd -P)"; `+
		`printf 'extra=%s\000' "${EXTRA_VAR-<unset>}"; printf 'old=%s\000' "${OLD_VAR-<unset>}"; `+
		`printf '%s\000' "$@"; exit `+strconv.Itoa(status)) + " stand-in"
}

func TestRecordedScriptRecordsTheRun(t *testing.T) {
	t.Parallel()

	for _, status := range []int{0, 3} {
		t.Run("exit "+strconv.Itoa(status), func(t *testing.T) {
			t.Parallel()

			r := newRecordedRun(t)

			out, pid, got := runScript(t, renderPOSIX(r.script, standInTool(status)),
				append(environWithout(warpFocusEnv), "OLD_VAR=inherited"))
			assert.Equal(t, status, got, "the script exits with the command's status")
			assert.NoFileExists(t, r.link, "a shell outside Warp has no focus link to record")

			realDir, err := filepath.EvalSymlinks(r.dir)
			require.NoError(t, err)

			want := append([]string{
				"cwd=" + realDir, "extra=it's $HOME\nnext", "old=<unset>", "-q", "-F", r.log, r.script.Binary,
			}, r.script.Args...)

			fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
			assert.Equal(t, want, fields, "script(1) gets the log, then the command, every argument intact")

			recordedPID, err := os.ReadFile(r.pid)
			require.NoError(t, err)
			assert.Equal(t, strconv.Itoa(pid)+"\n", string(recordedPID), "the PID file names the waiting shell")

			exit, err := os.ReadFile(r.exit)
			require.NoError(t, err)
			assert.Equal(t, strconv.Itoa(status)+"\n", string(exit))
			assert.NoFileExists(t, r.exit+".tmp", "the exit status is renamed into place")
		})
	}
}

func TestRecordedScriptRecordsItsTabsFocusLink(t *testing.T) {
	t.Parallel()

	// A value that isn't a link names the file a shell that ran it would make, under
	// <root>, the recorded run's folder's parent.
	const injection = "$(touch <root>/injected) `touch <root>/injected` it's"

	tests := []struct {
		name string
		// value is WARP_FOCUS_URL's, or unset for none.
		value string
		unset bool
		want  string // the link file's contents, or "" for none
	}{
		{name: "in Warp", value: warpTestLink, want: warpTestLink + "\n"},
		{name: "outside Warp, under set -u", unset: true},
		{name: "an empty link"},
		{name: "a value that isn't a link is written as it is, and never run", value: injection, want: injection + "\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := newRecordedRun(t)
			root := filepath.Dir(r.dir)
			value := strings.ReplaceAll(tt.value, "<root>", root)

			env := environWithout(warpFocusEnv)
			if !tt.unset {
				env = append(env, warpFocusEnv+"="+value)
			}

			_, pid, status := runScript(t, renderPOSIX(r.script, standInTool(4)), env)
			assert.Equal(t, 4, status, "the command runs, and its status is the script's, link or none")

			recordedPID, err := os.ReadFile(r.pid)
			require.NoError(t, err)
			assert.Equal(t, strconv.Itoa(pid)+"\n", string(recordedPID), "the shell is recorded, link or none")

			exit, err := os.ReadFile(r.exit)
			require.NoError(t, err)
			assert.Equal(t, "4\n", string(exit))

			assert.NoFileExists(t, filepath.Join(root, "injected"), "the value is never run")

			if tt.want == "" {
				assert.NoFileExists(t, r.link, "no link, no file")

				return
			}

			link, err := os.ReadFile(r.link)
			require.NoError(t, err)
			assert.Equal(t, strings.ReplaceAll(tt.want, "<root>", root), string(link))
		})
	}

	t.Run("no link file asked for", func(t *testing.T) {
		t.Parallel()

		r := newRecordedRun(t)
		r.script.Record.LinkFile = ""

		script := renderPOSIX(r.script, standInTool(0))
		assert.NotContains(t, string(script), warpFocusEnv, "a recording without a link file never reads the link")

		_, _, status := runScript(t, script, append(environWithout(warpFocusEnv), warpFocusEnv+"="+warpTestLink))
		assert.Zero(t, status)
		assert.NoFileExists(t, r.link)
	})
}

func TestRecordedScriptStopsBeforeTheCommand(t *testing.T) {
	t.Parallel()

	// An invalid name stops a special built-in, and some shells (dash) then exit at once,
	// before || finish 1 records the status; the app then sees the shell gone without one.
	tests := []struct {
		name   string
		mutate func(s *Script, root string)
		sure   bool
	}{
		{
			name:   "the folder is missing",
			mutate: func(s *Script, root string) { s.Dir = filepath.Join(root, "gone") },
			sure:   true,
		},
		{
			name: "an invalid variable name",
			mutate: func(s *Script, root string) {
				s.Env["A;touch "+filepath.Join(root, "injected")+";B"] = "v"
			},
		},
		{
			name: "an invalid name to unset",
			mutate: func(s *Script, root string) {
				s.Unset = append(s.Unset, "C$(touch "+filepath.Join(root, "injected")+")")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := newRecordedRun(t)
			root := filepath.Dir(r.dir)
			marker := filepath.Join(root, "command-ran")
			tt.mutate(&r.script, root)

			tool := textutil.ShellQuote(posixShell) + " -c " + textutil.ShellQuote("touch "+textutil.ShellQuote(marker)) + " stand-in"

			_, pid, status := runScript(t, renderPOSIX(r.script, tool), os.Environ())
			assert.NotZero(t, status, "the script fails")

			assert.NoFileExists(t, marker, "the command never runs")
			assert.NoFileExists(t, filepath.Join(root, "injected"))

			recordedPID, err := os.ReadFile(r.pid)
			require.NoError(t, err, "the shell is recorded before anything can fail")
			assert.Equal(t, strconv.Itoa(pid)+"\n", string(recordedPID))

			exit, err := os.ReadFile(r.exit)
			if !tt.sure && errors.Is(err, fs.ErrNotExist) {
				return
			}

			require.NoError(t, err)
			assert.Equal(t, "1\n", string(exit), "the failure is recorded, so the app sees it at once")
		})
	}
}

func TestRecordedScriptReadsNoPrompt(t *testing.T) {
	t.Parallel()

	s := followedRun()
	s.PromptFile = "/work/prompt.md"

	for _, last := range []bool{false, true} {
		s.PromptLast = last
		script := string(POSIXRenderer{}.Render(s))

		assert.NotContains(t, script, "prompt")
		assert.NotContains(t, script, "exec ")
		assert.Contains(t, script, "\n/usr/bin/script -q -F '/data/script-runs/42.log' '/work/bin/magex' "+
			"'version:bump' 'bump=patch' 'branch=master' 'push=true'\n")
	}
}
