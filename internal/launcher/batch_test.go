package launcher

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The batch starter's nickname, which the harness's library holds once withBatches runs.
const batchStarter = "Fix repo alerts"

// errNoFixLeft is the Security tab's refusal of a batch with nothing left to start.
var errNoFixLeft = errors.New("every fix is handled")

// fakeBatches answers a batch's alerts by their keys, and its units, one per alert, the
// alert's own line, or fails; leftOut names what each plan leaves out.
type fakeBatches struct {
	open    map[string]OpenAlert
	err     error
	planErr error
	leftOut []string
}

func (f fakeBatches) OpenAlerts(_ context.Context, keys []string) ([]FoundAlert, error) {
	out := make([]FoundAlert, len(keys))

	for i, key := range keys {
		a, ok := f.open[key]
		out[i] = FoundAlert{OpenAlert: a, Found: ok}
	}

	return out, f.err
}

func (f fakeBatches) PlanBatch(_ context.Context, _ repo.Name, keys []string) (PlannedBatch, error) {
	if f.planErr != nil {
		return PlannedBatch{}, f.planErr
	}

	out := PlannedBatch{LeftOut: slices.Clone(f.leftOut)}

	for _, key := range keys {
		a := f.open[key].Alert
		line := prompts.FixUnit{Kind: a.Kind, Severity: a.Severity, Alerts: 1}

		if a.Kind == prompts.AlertDependabot {
			line.Package, line.Ecosystem, line.Manifest, line.To = a.Package, a.Ecosystem, a.ManifestPath, a.PatchedVersion
		} else {
			line.Rule, line.Tool, line.Places, line.Files = a.Rule, a.Tool, 1, []string{"internal/auth/login.go"}
		}

		out.Units = append(out.Units, PlannedUnit{Key: "unit:" + key, Alerts: []string{key}, Line: line})
	}

	return out, nil
}

// withBatches gives the harness's library the starters for security alerts, the batch's
// among them, and its launcher the open alerts through a BatchReader too.
func (h *launchHarness) withBatches(t *testing.T) {
	t.Helper()

	h.withAlerts(t)

	_, err := prompts.NewService(prompts.Config{Store: h.prompts}).AddStarter(t.Context(), prompts.StarterFixRepositoryAlerts)
	require.NoError(t, err)

	h.cfg.Batches = fakeBatches{open: exampleAlerts()}
}

// batchRequest asks to fix the alerts keys on the harness's clone with the prompt nickname.
func (h *launchHarness) batchRequest(t *testing.T, nickname string, keys ...string) RepoLaunchRequest {
	t.Helper()

	req := h.repoRequest(t)
	req.PromptID, req.Alerts = h.promptID(t, nickname), keys

	return req
}

func TestABatchFillsItsChecklistInAndIsRecordedWithItsUnits(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withBatches(t)
	fixes := h.withFixes()

	req := h.batchRequest(t, batchStarter, dependabotAlert, codeAlert)

	preview, err := h.service().PreviewRepo(t.Context(), req)
	require.NoError(t, err)
	require.NotNil(t, preview.Worktree)
	assert.Equal(t, "sec-example-repo-20260314", preview.Worktree.Name, "a batch's task names its repository")

	res, _, prompt := h.launchRepo(t, req)
	assert.Equal(t, "sec-example-repo-20260314", res.Worktree)
	assert.Equal(t, batchStarter, res.Prompt)
	assert.Empty(t, res.Notice)

	assert.Contains(t, prompt, "Fix the security alerts of acme-org/example-repo that the checklist below names")
	assert.Contains(t, prompt, "\n"+fixlist.Marker+"\nthen each line below as it is, its tag ([U1], [U2], ...) kept:\n"+
		"- [ ] [U1] Bump golang.org/x/net (Go) in go.mod to 0.31.0 — 1 alert, worst high\n"+
		"- [ ] [U2] Fix go/clear-text-logging (CodeQL) at 1 place in 1 file: internal/auth/login.go — 1 alert, worst medium\n")
	assert.Contains(t, prompt, "You are in a fresh worktree, sec-example-repo-20260314,")
	assert.NotContains(t, prompt, "GHSA-2c6m-9xrv-q8fj", "no one alert's values")

	recorded := fixes.all()
	require.Len(t, recorded, 1)
	assert.Empty(t, recorded[0].Alert)
	assert.Equal(t, []StartedUnit{
		{Key: "unit:" + dependabotAlert, Alerts: []string{dependabotAlert}},
		{Key: "unit:" + codeAlert, Alerts: []string{codeAlert}},
	}, recorded[0].Units)
	assert.Equal(t, "worktree-sec-example-repo-20260314", recorded[0].Branch)
	assert.Equal(t, h.taskWorktree("sec-example-repo-20260314"), recorded[0].Worktree)
}

func TestABatchTakesTheOneAlertAFixOfOneNames(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withBatches(t)
	fixes := h.withFixes()

	req := h.alertRequest(t, batchStarter, dependabotAlert)
	_, _, prompt := h.launchRepo(t, req)
	assert.Contains(t, prompt, "- [ ] [U1] Bump golang.org/x/net (Go) in go.mod to 0.31.0 — 1 alert, worst high\n")
	assert.NotContains(t, prompt, "- [ ] [U2]")
	require.Len(t, fixes.all(), 1)
	assert.Len(t, fixes.all()[0].Units, 1, "the window's Fix of one alert, with a batch prompt, is a batch of its unit")

	single := h.batchRequest(t, "Fix security alert", dependabotAlert)
	_, _, prompt = h.launchRepo(t, single)
	assert.Contains(t, prompt, "Fix Dependabot alert GHSA-2c6m-9xrv-q8fj", "one alert in the list, for a prompt for one")
	assert.Equal(t, dependabotAlert, fixes.all()[1].Alert)
	assert.Nil(t, fixes.all()[1].Units)
}

func TestABatchSaysWhatItLeftOut(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withBatches(t)
	h.cfg.Batches = fakeBatches{open: exampleAlerts(), leftOut: []string{"axios", "go/sql-injection"}}

	req := h.batchRequest(t, batchStarter, dependabotAlert)
	want := "Left out of this session, as something already handles them or they're no longer open: axios and go/sql-injection."

	got, err := h.service().ResolveRepo(t.Context(), req)
	require.NoError(t, err)
	assert.Equal(t, want, got.Notice)

	res, _, _ := h.launchRepo(t, req)
	assert.Equal(t, want, res.Notice)
}

func TestABatchRefusesWhatItCantFix(t *testing.T) {
	t.Parallel()

	const closed = "dependabot:acme-org/example-repo#99"

	sample := exampleAlerts()
	a := sample[dependabotAlert]
	a.Sample = true
	sample[dependabotAlert] = a

	tests := []struct {
		name    string
		prompt  string
		keys    []string
		batches BatchReader
		every   bool
		want    error
		message string
	}{
		{
			name: "alerts of two repositories", prompt: batchStarter, keys: []string{dependabotAlert, otherRepoAlert},
			want: ErrAlertElsewhere, message: "That alert is on acme-org/other-repo, not acme-org/example-repo.",
		},
		{
			name: "an alert closed", prompt: batchStarter, keys: []string{dependabotAlert, closed}, want: ErrAlertGone,
			message: "That alert isn't open any more, or the Security tab is off. Check the Security tab.",
		},
		{
			name: "a kind the prompt doesn't cover", prompt: batchStarter, keys: []string{codeAlert, secretAlert},
			want:    prompts.ErrWrongKind,
			message: "“Fix repo alerts” isn't for leaked secrets. Pick a prompt that covers them.",
		},
		{
			name: "a leaked secret, whatever the prompt covers", prompt: "Fix every alert", every: true,
			keys: []string{codeAlert, secretAlert}, want: ErrSecretInBatch,
			message: "A leaked secret is never fixed with others: revoke it first, then fix it alone.",
		},
		{
			name: "a sample alert", prompt: batchStarter, keys: []string{codeAlert, dependabotAlert},
			batches: fakeBatches{open: sample}, want: ErrSampleAlert,
			message: "Fix is off on sample alerts: their repositories are samples, not yours.",
		},
		{
			name: "no alert", prompt: batchStarter, want: ErrNoAlert,
			message: "“Fix repo alerts” fixes a repository's security alerts: launch it from the repository on the Security tab.",
		},
		{
			name: "many alerts for a prompt for one", prompt: "Fix security alert", keys: []string{dependabotAlert, codeAlert},
			want: ErrOneAlert, message: "“Fix security alert” fixes one alert at a time. Pick a prompt that fixes many alerts at once.",
		},
		{
			name: "no batch reader", prompt: batchStarter, keys: []string{dependabotAlert}, batches: nilBatches{},
			want: ErrAlertGone, message: "That alert isn't open any more, or the Security tab is off. Check the Security tab.",
		},
		{
			name: "the alerts can't be read", prompt: batchStarter, keys: []string{dependabotAlert},
			batches: fakeBatches{open: exampleAlerts(), err: errAlertsDown}, want: errAlertsDown,
		},
		{
			name: "nothing left to start", prompt: batchStarter, keys: []string{dependabotAlert},
			batches: fakeBatches{open: exampleAlerts(), planErr: uierr.New("Each fix ticked is already being handled.", errNoFixLeft)},
			want:    errNoFixLeft, message: "Each fix ticked is already being handled.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := newLaunchHarness(t)
			h.withBatches(t)

			if tt.every {
				h.withEveryAlertsBatch(t)
			}

			h.useBatches(tt.batches)

			requireBatchRefused(t, h, h.batchRequest(t, tt.prompt, tt.keys...), tt.want, tt.message)
		})
	}
}

// requireBatchRefused requires every repoCall to refuse req with want, in words when words
// is set, and to start and make nothing.
func requireBatchRefused(t *testing.T, h *launchHarness, req RepoLaunchRequest, want error, words string) {
	t.Helper()

	for name, call := range repoCalls() {
		err := call(t.Context(), h.service(), req)
		require.ErrorIs(t, err, want, name)

		if words != "" {
			assert.Equal(t, words, uierr.Message(err), name)
		}
	}

	assert.Empty(t, h.iterm.opened, "nothing starts")
	assert.Empty(t, h.maker.ensures(), "no worktree is made")
}

// withEveryAlertsBatch gives the harness's library a batch prompt, "Fix every alert", that
// covers every kind of alert, leaked secrets among them.
func (h *launchHarness) withEveryAlertsBatch(t *testing.T) {
	t.Helper()

	every := alertInput("Fix every alert", prompts.AlertKinds()...)
	every.Body = "Fix these in {{.Repo}}:\n{{.FixUnits}}\n"

	_, err := prompts.NewService(prompts.Config{Store: h.prompts}).Create(t.Context(), every)
	require.NoError(t, err)
}

// useBatches has the harness's launcher read batches through b, none for nilBatches, and
// keeps the reader withBatches gave it for nil.
func (h *launchHarness) useBatches(b BatchReader) {
	switch b.(type) {
	case nil:
	case nilBatches:
		h.cfg.Batches = nil
	default:
		h.cfg.Batches = b
	}
}

// nilBatches stands for a launcher given no BatchReader.
type nilBatches struct{}

func (nilBatches) OpenAlerts(context.Context, []string) ([]FoundAlert, error) { return nil, nil }

func (nilBatches) PlanBatch(context.Context, repo.Name, []string) (PlannedBatch, error) {
	return PlannedBatch{}, nil
}

// alertInput is a prompt for security alerts named nickname, covering kinds.
func alertInput(nickname string, kinds ...prompts.AlertKind) prompts.Input {
	return prompts.Input{
		Name: nickname + " prompt", Nickname: nickname, AppliesTo: prompts.AppliesToAlert, AlertKinds: kinds,
		Body: "Fix the alert at {{.AlertURL}} in {{.Repo}}.",
	}
}

func TestAlertKeysTakeEachOnceTheListFirst(t *testing.T) {
	t.Parallel()

	req := RepoLaunchRequest{Alerts: []string{codeAlert, "", dependabotAlert, codeAlert}, Alert: dependabotAlert}
	assert.Equal(t, []string{codeAlert, dependabotAlert}, req.alertKeys())
	assert.Empty(t, RepoLaunchRequest{}.alertKeys())
	assert.Equal(t, []string{secretAlert}, RepoLaunchRequest{Alert: secretAlert}.alertKeys())
	assert.True(t, strings.HasPrefix(prompts.BatchTask(repo.Name{Owner: acmeOrg, Repo: exampleRepo}, "20260314"), "sec-"))
}

// fakeFixTasks answers the tasks a repository's fixes were recorded under.
type fakeFixTasks []string

func (f fakeFixTasks) FixTasks(context.Context, repo.Name) ([]string, error) {
	return f, nil
}

func TestAFixNeverTakesATaskAFixWasRecordedUnder(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withBatches(t)
	h.cfg.FixTasks = fakeFixTasks{"sec-example-repo-20260314", "sec-net-20260314"}

	h.launchRepo(t, h.batchRequest(t, batchStarter, dependabotAlert))
	h.launchRepo(t, h.alertRequest(t, "Fix security alert", dependabotAlert))
	h.launchRepo(t, h.repoRequest(t))

	made := h.maker.ensures()
	require.Len(t, made, 3)
	assert.Equal(t, []string{"sec-example-repo-20260314", "sec-net-20260314"}, made[0].Taken, "a batch's")
	assert.Equal(t, []string{"sec-example-repo-20260314", "sec-net-20260314"}, made[1].Taken, "a fix of one alert's")
	assert.Empty(t, made[2].Taken, "an upgrade of the dependencies takes any free name")
}

func TestAFixOfOneAlertABatchClaimsIsRefused(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withAlerts(t)

	claimed := exampleAlerts()
	a := claimed[dependabotAlert]
	a.ClaimedBy = "sec-example-repo-20260314"
	claimed[dependabotAlert] = a
	h.cfg.Alerts = fakeAlerts{open: claimed}

	requireBatchRefused(t, h, h.alertRequest(t, "Fix security alert", dependabotAlert), ErrAlertClaimed,
		"The batch sec-example-repo-20260314 already took this alert on. Fix it alone once that batch is done with it.")
}

func TestARecordTheSecurityTabRefusesInWordsIsSaidAndNotTriedAgain(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withBatches(t)
	fixes := h.withFixes()
	fixes.err = uierr.New("The batch sec-example-repo-20260314 already took on some of these fixes, so this one isn't "+
		"recorded.", errNoFixLeft)

	res, _, _ := h.launchRepo(t, h.batchRequest(t, batchStarter, dependabotAlert))
	assert.Equal(t, "The session started, but the Security tab didn't record its fix: The batch "+
		"sec-example-repo-20260314 already took on some of these fixes, so this one isn't recorded. Its rows won't "+
		"follow this session.", res.Notice)
	assert.Len(t, fixes.all(), 1, "refused in words, it isn't tried again")
}

func TestABatchAlwaysRunsInAWorktreeOfItsOwn(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withBatches(t)
	fixes := h.withFixes()

	inClone := alertInput("Fix in the clone", prompts.AlertDependabot, prompts.AlertCodeScanning)
	inClone.Body, inClone.Worktree = "Fix these in {{.Repo}}:\n{{.FixUnits}}\n", new(false)
	_, err := prompts.NewService(prompts.Config{Store: h.prompts}).Create(t.Context(), inClone)
	require.NoError(t, err)

	res, _, _ := h.launchRepo(t, h.batchRequest(t, "Fix in the clone", dependabotAlert))
	assert.Equal(t, "sec-example-repo-20260314", res.Worktree, "whatever the prompt's worktree says")
	require.Len(t, fixes.all(), 1, "so it is recorded")
	assert.NotEmpty(t, fixes.all()[0].Units)

	err = batchWorktree(Resolution{Worktree: Toggle{Value: false}})
	require.ErrorIs(t, err, ErrBatchWorktree)
	assert.Equal(t, "A batch of fixes always runs in a worktree of its own: turn the worktree on to launch it.",
		uierr.Message(err))
	assert.NoError(t, batchWorktree(Resolution{Worktree: Toggle{Value: true}}))
}
