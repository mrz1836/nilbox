package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/pane"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// archives is the call that archives a pane, as shellPane names it.
const archives = "panes archive"

// agentBusy is Pane's answer to an archive while an agent in the pane is still busy.
const agentBusy = `{"ok":false,"paneId":"` + panePaneID + `","blocked":{"code":"agent-busy","message":"Claude · Review ` +
	`(panel ` + panePanelID + `) is mid-turn. Archiving would stop it."}}`

// paneEntry is a pane as panes list gives it: id, of folder, owned as ownership says.
func paneEntry(id, folder, ownership string) string {
	return `{"id":"` + id + `","name":"x","worktreePath":"` + paths.Resolved(folder) + `","repoId":2,"ownership":"` +
		ownership + `"}`
}

// panesOf is a panes list answer of panes.
func panesOf(panes ...string) string {
	return `{"ok":true,"panes":[` + strings.Join(panes, ",") + `]}`
}

// removedTidy is a shellPane whose worktree the app has just removed, and the tidy-up over
// its Pane, logging into logs.
func removedTidy(t *testing.T) (*shellPane, *PaneTidy, *testutil.Logs) {
	t.Helper()

	p := newShellPane(t)
	require.NoError(t, os.RemoveAll(p.worktree))

	logs := &testutil.Logs{}

	return p, newPaneTidy(p.access, logs.Logger()), logs
}

// working runs tidy's worker, as the shell does, and returns what stops it as the shell's
// quit does: it cancels the worker's context and waits for the worker to return.
func working(t *testing.T, tidy *PaneTidy) (stop func()) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		tidy.Run(ctx)
	}()

	return func() {
		cancel()
		<-done
	}
}

// answering has p's Pane answer the call words with what answer returns, waiting in it as
// it waits, and every other call as before.
func answering(p *shellPane, words string, answer func(ctx context.Context) ([]byte, error)) {
	before := p.run.Script
	p.run.Script = func(ctx context.Context, argv []string) ([]byte, []byte, error) {
		if at := slices.Index(argv, p.shim); at >= 0 && len(argv) > at+2 && argv[at+1]+" "+argv[at+2] == words {
			out, err := answer(ctx)

			return out, nil, err
		}

		return before(ctx, argv)
	}
}

// hung answers like a Pane that never answers: it waits until the call's context ends.
func hung(ctx context.Context) ([]byte, error) {
	<-ctx.Done()

	return nil, ctx.Err()
}

func TestTheTidyUpArchivesTheAdoptedPaneOfTheRemovedFolderAlone(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p, tidy, logs := removedTidy(t)
		p.answers[listsPanes] = panesOf(
			paneEntry("made-by-pane", p.worktree, "pane"),
			paneEntry("the-clone", p.clone, "external"),
			paneEntry("a-subfolder", p.nested, "external"),
			paneEntry(panePaneID, p.worktree, "external"),
		)
		stop := working(t, tidy)

		tidy.Removed(t.Context(), p.worktree)
		synctest.Wait()
		stop()

		assert.Equal(t, []string{listsPanes, archives}, p.commands(), "Pane is never started, nor asked anything more")

		archive := p.call(archives)
		assert.Equal(t, panePaneID, after(t, archive, "--pane"), "the adopted pane of that exact folder")
		assert.NotContains(t, archive, "--force")
		assert.NotContains(t, archive, "--remove-worktree")
		assert.Contains(t, logs.String(), "archived the pane of a removed worktree in Pane")
		assert.NotContains(t, logs.String(), "level=WARN")
	})
}

// TestARemovalNeverWaitsOnPane tells the tidy-up of three removals while its worker waits on
// a Pane that never answers: each returns at once, the worker asks Pane once for all three,
// and gives up on them together when the batch's ten seconds are up.
func TestARemovalNeverWaitsOnPane(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p, tidy, logs := removedTidy(t)
		answering(p, listsPanes, hung)

		stop := working(t, tidy)

		first := filepath.Join(filepath.Dir(p.worktree), "pr-8")
		tidy.Removed(t.Context(), first)
		synctest.Wait() // the worker waits on Pane

		start := time.Now()

		tidy.Removed(t.Context(), p.worktree)
		tidy.Removed(t.Context(), filepath.Join(filepath.Dir(p.worktree), "pr-9"))
		assert.Zero(t, time.Since(start), "told while the worker waits on Pane, and returned at once")

		synctest.Wait()
		time.Sleep(2 * tidyBatch)
		synctest.Wait()
		stop()

		assert.Equal(t, []string{listsPanes, listsPanes}, p.commands(),
			"one listing for the first, one for the two told while it waited")
		assert.Equal(t, 3, strings.Count(logs.String(), "level=WARN msg=\"could not archive the pane of a removed worktree"))
	})
}

func TestTheTidyUpBoundsEachBatchAtTenSeconds(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p, tidy, logs := removedTidy(t)
		other := filepath.Join(filepath.Dir(p.worktree), "pr-8")
		listed := panesOf(paneEntry(panePaneID, p.worktree, "external"), paneEntry(paneHolder, other, "external"))

		var archivedFor time.Duration

		start := time.Now()

		answering(p, listsPanes, func(context.Context) ([]byte, error) {
			time.Sleep(6 * time.Second) // a slow Pane

			return []byte(listed), nil
		})
		answering(p, archives, func(ctx context.Context) ([]byte, error) {
			_, err := hung(ctx)
			archivedFor = time.Since(start)

			return nil, err
		})

		// Both are queued before the worker starts, so they make one batch.
		tidy.Removed(t.Context(), p.worktree)
		tidy.Removed(t.Context(), other)

		stop := working(t, tidy)

		synctest.Wait()
		time.Sleep(time.Minute)
		synctest.Wait()
		stop()

		assert.Equal(t, tidyBatch, archivedFor, "the listing and the archives share the batch's ten seconds")
		assert.Equal(t, []string{listsPanes, archives}, p.commands(), "one listing for both; nothing asked once the batch is up")
		assert.Equal(t, 2, strings.Count(logs.String(), context.DeadlineExceeded.Error()))
	})
}

func TestTheTidyUpNeverStartsPane(t *testing.T) {
	t.Parallel()

	tidied := func(t *testing.T, p *shellPane, tidy *PaneTidy) {
		t.Helper()

		stop := working(t, tidy)

		tidy.Removed(t.Context(), p.worktree)
		synctest.Wait()
		stop()
	}

	t.Run("not installed", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			p, _, logs := removedTidy(t)
			p.access, _ = newPane(Options{Runner: p.run, Home: p.home}, paneSettingsFake{set: p.set},
				[]string{"SHELL=/bin/sh", "HOME=" + p.home}, []string{t.TempDir()}, nil)

			tidied(t, p, newPaneTidy(p.access, logs.Logger()))
			assert.Empty(t, p.run.Calls(), "nothing is run")
		})
	})

	t.Run("never started", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			p, tidy, _ := removedTidy(t)
			require.NoError(t, os.Remove(p.shim))

			tidied(t, p, tidy)
			assert.Empty(t, p.run.Calls(), "nothing is run")
		})
	})

	t.Run("quit", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			p, tidy, logs := removedTidy(t)
			p.running = false

			tidied(t, p, tidy)
			assert.Equal(t, []string{listsPanes}, p.commands(), "asked once, never opened")
			assert.Contains(t, logs.String(), "level=DEBUG msg=\"no Pane to tidy after a removed worktree\"")
		})
	})
}

func TestTheTidyUpLeavesAFolderMadeAgain(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p, tidy, logs := removedTidy(t)
		p.answers[listsPanes] = listing(panePaneID, p.worktree)

		// A launch on the same item made the worktree again, at the same path, before the
		// tidy-up came to it.
		gitWorktree(t, p.clone, p.worktree, "pr-7")

		stop := working(t, tidy)

		tidy.Removed(t.Context(), p.worktree)
		synctest.Wait()
		stop()

		assert.Empty(t, p.run.Calls(), "the pane may run the new launch's agent, so Pane is asked nothing")
		assert.Contains(t, logs.String(), "its folder is there again")
	})
}

func TestTheTidyUpLeavesAFolderSomethingElseHoldsInPane(t *testing.T) {
	t.Parallel()

	for name, holder := range map[string]string{
		"a launch":         "the launch of example-repo #7 (Claude · Review)",
		"Open in terminal": shellHolder,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				held := newHeldOpens()
				logs := &testutil.Logs{}
				access := &paneAccess{prefs: paneSettingsFake{}, pane: held}
				tidy := newPaneTidy(access, logs.Logger())

				var wg sync.WaitGroup

				wg.Go(func() {
					assert.NoError(t, access.withFolder(paneDir, holder, func() error {
						<-held.release

						return nil
					}))
				})

				synctest.Wait()

				stop := working(t, tidy)

				tidy.Removed(t.Context(), paneDir)
				synctest.Wait()
				stop()

				assert.Empty(t, held.asked(), "no pane of the folder is archived while it is held")
				assert.Contains(t, logs.String(), `holder="`+holder+`"`, "the log names what holds it")

				close(held.release)
				wg.Wait()
			})
		})
	}
}

// archiving is a Pane that holds each archive it is asked for until the test lets it go,
// saying as each arrives, and opens any launch.
type archiving struct {
	opening

	asked   chan string
	release chan struct{}
}

func (a archiving) ArchiveAt(_ context.Context, _ []pane.PaneInfo, dir string) ([]string, error) {
	a.asked <- dir

	<-a.release

	return []string{panePaneID}, nil
}

func TestALaunchOnAFolderBeingTidiedIsRefusedAtOnceInWords(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		gone := filepath.Join(t.TempDir(), "pr-7")
		slow := archiving{
			opening: func(context.Context, pane.Launch, pane.Options) (pane.Result, error) {
				return pane.Result{PaneID: panePaneID, PanelID: panePanelID}, nil
			},
			asked: make(chan string, 1), release: make(chan struct{}),
		}
		access := &paneAccess{prefs: paneSettingsFake{}, pane: slow}
		tidy := newPaneTidy(access, nil)
		stop := working(t, tidy)

		tidy.Removed(t.Context(), gone)
		assert.Equal(t, gone, <-slow.asked)

		_, err := access.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: gone})
		require.ErrorIs(t, err, errFolderBusy, "refused while the tidy-up asks Pane, without waiting")
		assert.Equal(t, "Pane is still archiving this worktree's old pane. Launch again in a few seconds.",
			uierr.Message(err))

		close(slow.release)
		synctest.Wait()
		stop()

		_, err = access.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: gone})
		require.NoError(t, err, "once the tidy-up is done, the folder takes the launch")
	})
}

func TestTheTidyUpLogsWhatPaneRefusedOrFailedAndGoesOn(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		answer, want string
	}{
		"a tab's unsent input": {
			`{"ok":false,"paneId":"` + panePaneID + `","blocked":{"code":"unsent-input"}}`,
			`level=INFO msg="Pane kept the pane of a removed worktree; it stays until archived in Pane"`,
		},
		"Pane not answering": {
			`{"ok":false,"error":{"code":"ERR_RUNPANE_DAEMON_TIMEOUT","message":"timed out"}}`,
			`level=WARN msg="could not archive the pane of a removed worktree in Pane"`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				p, tidy, logs := removedTidy(t)
				p.answers[listsPanes] = listing(panePaneID, p.worktree)
				p.answers[archives] = tt.answer
				stop := working(t, tidy)

				tidy.Removed(t.Context(), p.worktree)
				synctest.Wait()
				time.Sleep(time.Hour)
				synctest.Wait()
				stop()

				assert.Equal(t, []string{listsPanes, archives}, p.commands(), "asked once, never forced, never again")
				assert.Contains(t, logs.String(), tt.want)
				assert.NotContains(t, logs.String(), "archived the pane")
			})
		})
	}
}

// TestTheTidyUpTriesAPaneKeptForABusyAgentAgain: Pane refuses to archive a pane whose agent
// it still counts as working, as it does for a minute or two after the agent exits, so the
// tidy-up tries again later, every check made again, twice at most.
func TestTheTidyUpTriesAPaneKeptForABusyAgentAgain(t *testing.T) {
	t.Parallel()

	// refusing answers an archive as busy times, then archives it.
	refusing := func(p *shellPane, busy int) {
		answering(p, archives, func(context.Context) ([]byte, error) {
			if busy > 0 {
				busy--

				return []byte(agentBusy), nil
			}

			return []byte(`{"ok":true,"paneId":"` + panePaneID + `","archived":true}`), nil
		})
	}

	// wait lets the worker run for d, then settles.
	wait := func(d time.Duration) {
		time.Sleep(d)
		synctest.Wait()
	}

	t.Run("archived on the second try", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			p, tidy, logs := removedTidy(t)
			p.answers[listsPanes] = listing(panePaneID, p.worktree)
			refusing(p, 1)

			stop := working(t, tidy)

			tidy.Removed(t.Context(), p.worktree)
			synctest.Wait()
			assert.Equal(t, []string{listsPanes, archives}, p.commands())
			assert.Contains(t, logs.String(), "trying again later")

			wait(tidyRetryAfter - time.Second)
			assert.Len(t, p.commands(), 2, "not before its time")

			wait(time.Second)
			assert.Equal(t, []string{listsPanes, archives, listsPanes, archives}, p.commands(), "listed and archived again")
			assert.Contains(t, logs.String(), "archived the pane of a removed worktree in Pane")

			wait(time.Hour)
			stop()
			assert.Len(t, p.commands(), 4, "done with")
		})
	})

	t.Run("left after its tries", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			p, tidy, logs := removedTidy(t)
			p.answers[listsPanes] = listing(panePaneID, p.worktree)
			refusing(p, 100)

			stop := working(t, tidy)

			tidy.Removed(t.Context(), p.worktree)
			synctest.Wait()
			wait(time.Hour)
			stop()

			assert.Equal(t, strings.Repeat(listsPanes+","+archives+",", 1+tidyRetries), strings.Join(p.commands(), ",")+",",
				"the first try and two more")
			assert.Contains(t, logs.String(), `level=INFO msg="Pane kept the pane of a removed worktree; it stays until archived in Pane"`)
			assert.NotContains(t, logs.String(), "level=WARN")
		})
	})

	t.Run("a folder made again since", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			p, tidy, logs := removedTidy(t)
			p.answers[listsPanes] = listing(panePaneID, p.worktree)
			refusing(p, 1)

			stop := working(t, tidy)

			tidy.Removed(t.Context(), p.worktree)
			synctest.Wait()
			gitWorktree(t, p.clone, p.worktree, "pr-7")
			wait(time.Hour)
			stop()

			assert.Equal(t, []string{listsPanes, archives}, p.commands(), "the try again checks the folder first")
			assert.Contains(t, logs.String(), "its folder is there again")
		})
	})
}

func TestTheTidyUpRunsOnItsOwnContext(t *testing.T) {
	t.Parallel()

	t.Run("a removal whose caller gave up", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			p, tidy, _ := removedTidy(t)
			p.answers[listsPanes] = listing(panePaneID, p.worktree)
			stop := working(t, tidy)

			ctx, cancel := context.WithCancel(t.Context())
			cancel()

			tidy.Removed(ctx, p.worktree)
			synctest.Wait()
			stop()

			assert.Equal(t, []string{listsPanes, archives}, p.commands(), "the pane is archived all the same")
		})
	})

	t.Run("the app quitting", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			p, tidy, logs := removedTidy(t)
			answering(p, listsPanes, hung)

			stop := working(t, tidy)

			tidy.Removed(t.Context(), p.worktree)
			synctest.Wait()

			start := time.Now()

			stop()
			assert.Zero(t, time.Since(start), "the quit ends the batch under way at once, and waits for it")
			assert.Contains(t, logs.String(), `level=DEBUG msg="the app quit before a removed worktree's pane was archived in Pane"`)
			assert.NotContains(t, logs.String(), "level=WARN")
		})
	})
}

func TestATidyUpTooFarBehindLeavesAPaneAndSaysSo(t *testing.T) {
	t.Parallel()

	logs := &testutil.Logs{}
	tidy := newPaneTidy(&paneAccess{prefs: paneSettingsFake{}, pane: &paneOpens{}}, logs.Logger())

	for i := range tidyQueue + 1 {
		tidy.Removed(t.Context(), filepath.Join(paneDir, strings.Repeat("x", i+1)))
	}

	assert.Equal(t, 1, strings.Count(logs.String(), "level=WARN msg=\"too many removed worktrees"), "the one past the queue")
	assert.Contains(t, logs.String(), filepath.Join(paneDir, strings.Repeat("x", tidyQueue+1)))
}
