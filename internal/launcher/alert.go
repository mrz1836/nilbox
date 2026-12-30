package launcher

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A fix of a security alert is a repository's launch whose prompt is one for security
// alerts (prompts.Prompt.IsAlert): the request names the open alert it fixes
// (RepoLaunchRequest.Alert), which the launcher reads through its AlertReader, so the
// prompt is filled in with the alert's values beside the repository's. Nothing else in the
// launch changes. Every one of ResolveRepo, PreviewRepo, and LaunchRepo refuses, in words
// the window shows:
//
//   - a prompt for security alerts with no alert named, and an alert named with a prompt
//     that isn't one for alerts;
//   - an alert that isn't open any more, or can't be read, as while the Security tab is
//     off;
//   - an alert on another repository than the launch's;
//   - an alert of a kind the prompt doesn't cover;
//   - a sample alert, which stands in for the user's own in a build from source: its
//     repository is a sample, never the user's to fix.
//
// Its task, the base of its worktree's name, is sec-<slug>-<YYYYMMDD> (prompts.AlertTask),
// and a fix that starts is recorded at once through the FixRecorder, with its task branch
// and worktree, so the Security tab's row follows its session and pull request from then
// on, whatever the window does next.

var (
	// ErrNoAlert is returned for a repository's launch with a prompt for security alerts
	// that names no alert to fix, or names one with a prompt for repositories.
	ErrNoAlert = errors.New("a prompt for security alerts needs the alert it fixes")

	// ErrAlertGone is returned for a launch naming a security alert that isn't open, or
	// that can't be read, as while the Security tab is off.
	ErrAlertGone = errors.New("the security alert isn't open")

	// ErrAlertElsewhere is returned for a launch naming a security alert on another
	// repository than the launch's.
	ErrAlertElsewhere = errors.New("the security alert is on another repository")

	// ErrSampleAlert is returned for a launch naming a sample security alert, which stands
	// in for the user's own in a build from source.
	ErrSampleAlert = errors.New("a sample security alert, on a sample repository")

	// ErrAlertClaimed is returned for a fix of one alert that a batch, not resolved, claims in
	// force: the batch is at it, whatever its session is doing.
	ErrAlertClaimed = errors.New("a batch already took the security alert on")
)

// AlertReader reads an open security alert, which a repository's launch with a prompt for
// security alerts fills its prompt in for. The app adapts the Security tab's service to it,
// so the launcher never imports it.
type AlertReader interface {
	// OpenAlert returns the open alert with key, as the Security tab names it, and whether
	// it is open: false for one closed or gone, and while the Security tab is off.
	OpenAlert(ctx context.Context, key string) (OpenAlert, bool, error)
}

// OpenAlert is an open security alert as a repository's launch reads it: the repository
// it is on, and what a prompt for alerts is filled in with; Sample reports one of the
// sample alerts a build from source stands in for the user's own, which no launch fixes;
// ClaimedBy is the task of the batch that claims it in force, which a fix of it alone
// waits for, "" for none. It never holds a secret. Every field is a plain value.
type OpenAlert struct {
	Repo      repo.Name
	Alert     prompts.Alert
	Sample    bool
	ClaimedBy string
}

// FixRecorder records each fix of a security alert a repository's launch starts, so the
// Security tab's row finds its session and its pull request from then on. The app adapts
// the Security tab's service to it, so the launcher never imports it.
type FixRecorder interface {
	RecordFix(ctx context.Context, fix StartedFix) error
}

// FixTasks reads the tasks a repository's fixes of security alerts were recorded under,
// resolved or not, as the Security tab follows each by its branch (worktree-<task>), so no
// fix's worktree takes one again on a day its branch is gone from the clone. The app adapts
// the Security tab's service to it.
type FixTasks interface {
	FixTasks(ctx context.Context, name repo.Name) ([]string, error)
}

// takenTasks are the tasks the fixes on the repository name were recorded under, none
// without a FixTasks.
func (s *Service) takenTasks(ctx context.Context, name repo.Name) ([]string, error) {
	if s.fixTasks == nil {
		return nil, nil
	}

	tasks, err := s.fixTasks.FixTasks(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("read the tasks of %s's fixes: %w", name, err)
	}

	return tasks, nil
}

// StartedFix is a fix of a security alert whose session started: the alert's key, as the
// Security tab names it, which names its repository too, or, for a batch, its fix units
// (Units, the alert ""); the task's branch its worktree was made on (worktree-<task>), that
// worktree's absolute folder, and when it started. Every field is a plain value.
type StartedFix struct {
	Alert    string
	Units    []StartedUnit
	Branch   string
	Worktree string
	At       time.Time
}

// unrecordedFix is what a fix's launch says when its session started but the Security tab
// couldn't record it, even on a second try.
const unrecordedFix = "The fix started, but the Security tab couldn't record it, so its row won't follow the " +
	"session or its pull request. Check the Security tab once the pull request is open."

// repoFix is what a repository's launch fixes: with a prompt for security alerts, one alert,
// by its key, or a batch's fix units; with one for failed workflow runs, a run; and none of
// them with any other prompt for repositories.
type repoFix struct {
	alert *prompts.Alert
	key   string
	batch *PlannedBatch
	run   *FailedRun
}

// launchFix returns what req's launch on the repository name with prompt fixes: nothing
// for a prompt for repositories; a batch for a batch prompt (launchBatch); else the one open
// alert req names (launchAlert). It refuses, in words the window shows, a prompt for
// security alerts with no alert, an alert with a prompt for repositories, and many alerts
// with a prompt that fixes one at a time. A failed run's fix is fixOf's.
func (s *Service) launchFix(ctx context.Context, req RepoLaunchRequest, name repo.Name, prompt prompts.Prompt,
) (repoFix, error) {
	keys := req.alertKeys()

	switch {
	case !prompt.IsAlert() && len(keys) == 0:
		return repoFix{}, nil
	case !prompt.IsAlert():
		return repoFix{}, uierr.New(fmt.Sprintf("“%s” isn't a prompt for security alerts. Pick one that "+
			"is to fix this alert.", prompt.Nickname), fmt.Errorf("%w: %q is for repositories", ErrNoAlert, prompt.Nickname))
	case len(keys) == 0 && prompt.Batch:
		return repoFix{}, uierr.New(fmt.Sprintf("“%s” fixes a repository's security alerts: launch it from the "+
			"repository on the Security tab.", prompt.Nickname), fmt.Errorf("%w: %q", ErrNoAlert, prompt.Nickname))
	case len(keys) == 0:
		return repoFix{}, uierr.New(fmt.Sprintf("“%s” fixes a security alert: launch it from the alert on "+
			"the Security tab.", prompt.Nickname), fmt.Errorf("%w: %q", ErrNoAlert, prompt.Nickname))
	case prompt.Batch:
		batch, err := s.launchBatch(ctx, keys, name, prompt)

		return repoFix{batch: batch}, err
	case len(keys) > 1:
		return repoFix{}, uierr.New(fmt.Sprintf("“%s” fixes one alert at a time. Pick a prompt that fixes many "+
			"alerts at once.", prompt.Nickname), fmt.Errorf("%w: %q, %d alerts", ErrOneAlert, prompt.Nickname, len(keys)))
	}

	alert, err := s.launchAlert(ctx, keys[0], name, prompt)
	if err != nil {
		return repoFix{}, err
	}

	return repoFix{alert: &alert, key: keys[0]}, nil
}

// launchAlert returns the open alert key, for a launch on the repository name with prompt,
// a prompt for security alerts that fixes one. It refuses, in words the window shows, an
// alert not open (or that can't be read), one checkAlert refuses, and one a batch claims.
func (s *Service) launchAlert(ctx context.Context, key string, name repo.Name, prompt prompts.Prompt,
) (prompts.Alert, error) {
	open, err := s.openAlert(ctx, key)
	if err != nil {
		return prompts.Alert{}, err
	}

	if err = checkAlert(key, open, name, prompt); err != nil {
		return prompts.Alert{}, err
	}

	if open.ClaimedBy != "" {
		return prompts.Alert{}, uierr.New(fmt.Sprintf("The batch %s already took this alert on. Fix it alone once that "+
			"batch is done with it.", open.ClaimedBy), fmt.Errorf("%w: %s by %s", ErrAlertClaimed, key, open.ClaimedBy))
	}

	return open.Alert, nil
}

// checkAlert refuses, in words the window shows, open, the alert key as read, for a launch
// on the repository name with prompt: a sample alert, one on another repository, and one of
// a kind the prompt doesn't cover.
func checkAlert(key string, open OpenAlert, name repo.Name, prompt prompts.Prompt) error {
	if open.Sample {
		return uierr.New("Fix is off on sample alerts: their repositories are samples, not yours.",
			fmt.Errorf("%w: %s", ErrSampleAlert, key))
	}

	if open.Repo.Key() != name.Key() {
		return uierr.New(fmt.Sprintf("That alert is on %s, not %s.", open.Repo, name),
			fmt.Errorf("%w: %s is on %s", ErrAlertElsewhere, key, open.Repo))
	}

	if kind := open.Alert.Kind; !prompt.CoversAlert(kind) {
		return uierr.New(fmt.Sprintf("“%s” isn't for %s. Pick a prompt that covers them.",
			prompt.Nickname, kind.Plural()), fmt.Errorf("%w: %q isn't for %s", prompts.ErrWrongKind, prompt.Nickname,
			kind.Plural()))
	}

	return nil
}

// alertGone is the error, in words the window shows, for the alert key that isn't open or
// can't be read, as while the Security tab is off.
func alertGone(key string) error {
	return uierr.New("That alert isn't open any more, or the Security tab is off. Check the Security tab.",
		fmt.Errorf("%w: %s", ErrAlertGone, key))
}

// openAlert reads the open alert with key, refusing, in words the window shows, one that
// isn't open or can't be read.
func (s *Service) openAlert(ctx context.Context, key string) (OpenAlert, error) {
	if s.alerts == nil {
		return OpenAlert{}, alertGone(key)
	}

	open, found, err := s.alerts.OpenAlert(ctx, key)

	switch {
	case err != nil:
		return OpenAlert{}, fmt.Errorf("read the security alert %s: %w", key, err)
	case !found:
		return OpenAlert{}, alertGone(key)
	default:
		return open, nil
	}
}

// recordFix records the fix of a security alert, or the batch, the planned launch p
// started, through the FixRecorder, at at, on a context the call's own cancel never
// reaches, so the window closing meanwhile never stops it. The session has started by then,
// so a record that fails is tried once more, then logged and said in the words it returns,
// for the launch's notice; "" once recorded, and for a launch that fixes no alert.
func (s *Service) recordFix(ctx context.Context, p planned, at time.Time) string {
	if s.fixes == nil || p.alert == nil && p.batch == nil || p.worktree == nil {
		return ""
	}

	fix := StartedFix{Alert: p.alertKey, Branch: p.worktree.Branch, Worktree: p.plan.Dir, At: at}
	what := p.alertKey

	if p.batch != nil {
		fix.Units, what = p.batch.started(), "a batch of "+strconv.Itoa(len(p.batch.Units))
	}

	record := context.WithoutCancel(ctx)

	err := s.fixes.RecordFix(record, fix)
	if _, refused := errors.AsType[*uierr.Error](err); err != nil && !refused {
		err = s.fixes.RecordFix(record, fix)
	}

	if err == nil {
		return ""
	}

	s.logger.WarnContext(ctx, "could not record the fix of the security alert", "alert", what, "error", err)

	if _, refused := errors.AsType[*uierr.Error](err); refused {
		// The Security tab refused it in words, as a batch whose fixes another took on meanwhile:
		// tried again it refuses again, and the words say why.
		return "The session started, but the Security tab didn't record its fix: " + uierr.Message(err) +
			" Its rows won't follow this session."
	}

	return unrecordedFix
}

// NewAlertPromptSource returns the prompts.AlertPreviewSource the prompt editor previews a
// prompt for security alerts with: an open alert's data, filled in the way a fix of it fills
// it, for its repository as the inbox last stored it, with the profile its launch would
// resolve to, and without any session facts or the clone's remote, which only a launch
// from a clone knows.
func NewAlertPromptSource(s *Service) prompts.AlertPreviewSource {
	return alertSource{s: s}
}

// alertSource is NewAlertPromptSource's AlertPreviewSource.
type alertSource struct {
	s *Service
}

// AlertPreviewData returns the data a fix of the open alert with key fills a prompt with,
// and the alert's kind.
func (a alertSource) AlertPreviewData(ctx context.Context, key string) (prompts.Data, prompts.AlertKind, error) {
	open, err := a.s.openAlert(ctx, key)
	if err != nil {
		return prompts.Data{}, "", err
	}

	w, err := a.s.loadWorld(ctx)
	if err != nil {
		return prompts.Data{}, "", err
	}

	facts, err := a.s.storedRepo(ctx, open.Repo)
	if err != nil {
		return prompts.Data{}, "", err
	}

	viewer, err := a.s.items.ViewerLogin(ctx)
	if err != nil {
		return prompts.Data{}, "", err
	}

	r := &resolver{w: w, item: subject{repo: open.Repo, trusted: true, repository: true}}
	r.org, r.repo = w.rules.For(open.Repo)
	r.agent, _ = r.inheritedAgent()

	data := prompts.AlertData(open.Repo, cmp.Or(w.rules.BaseBranch(open.Repo), facts.DefaultBranch), "", open.Alert)
	data.Profile, data.Me = w.settings.DefaultProfiles[r.agent.ID], viewer

	if inherited, _, profileErr := r.inheritedProfile(); profileErr == nil {
		data.Profile = inherited.Name
	}

	return data, open.Alert.Kind, nil
}
