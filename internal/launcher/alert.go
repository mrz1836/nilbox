package launcher

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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
// sample alerts a build from source stands in for the user's own, which no launch fixes.
// It never holds a secret. Every field is a plain value.
type OpenAlert struct {
	Repo   repo.Name
	Alert  prompts.Alert
	Sample bool
}

// FixRecorder records each fix of a security alert a repository's launch starts, so the
// Security tab's row finds its session and its pull request from then on. The app adapts
// the Security tab's service to it, so the launcher never imports it.
type FixRecorder interface {
	RecordFix(ctx context.Context, fix StartedFix) error
}

// StartedFix is a fix of a security alert whose session started: the alert's key, as the
// Security tab names it, which names its repository too, the task's branch its worktree was
// made on (worktree-<task>), that worktree's absolute folder, and when it started. Every
// field is a plain value.
type StartedFix struct {
	Alert    string
	Branch   string
	Worktree string
	At       time.Time
}

// unrecordedFix is what a fix's launch says when its session started but the Security tab
// couldn't record it, even on a second try.
const unrecordedFix = "The fix started, but the Security tab couldn't record it, so its row won't follow the " +
	"session or its pull request. Check the Security tab once the pull request is open."

// launchAlert returns the open alert req names for its launch on the repository name with
// prompt, and whether it names one: none for a prompt for repositories. It refuses, in
// words the window shows, a prompt for security alerts with no alert, an alert with a
// prompt for repositories, an alert not open, one on another repository, and one of a kind
// the prompt doesn't cover.
func (s *Service) launchAlert(ctx context.Context, req RepoLaunchRequest, name repo.Name, prompt prompts.Prompt,
) (prompts.Alert, bool, error) {
	switch {
	case !prompt.IsAlert() && req.Alert == "":
		return prompts.Alert{}, false, nil
	case !prompt.IsAlert():
		return prompts.Alert{}, false, uierr.New(fmt.Sprintf("“%s” isn't a prompt for security alerts. Pick one that "+
			"is to fix this alert.", prompt.Nickname), fmt.Errorf("%w: %q is for repositories", ErrNoAlert, prompt.Nickname))
	case req.Alert == "":
		return prompts.Alert{}, false, uierr.New(fmt.Sprintf("“%s” fixes a security alert: launch it from the alert on "+
			"the Security tab.", prompt.Nickname), fmt.Errorf("%w: %q", ErrNoAlert, prompt.Nickname))
	}

	open, err := s.openAlert(ctx, req.Alert)
	if err != nil {
		return prompts.Alert{}, false, err
	}

	if open.Sample {
		return prompts.Alert{}, false, uierr.New("Fix is off on sample alerts: their repositories are samples, not yours.",
			fmt.Errorf("%w: %s", ErrSampleAlert, req.Alert))
	}

	if open.Repo.Key() != name.Key() {
		return prompts.Alert{}, false, uierr.New(fmt.Sprintf("That alert is on %s, not %s.", open.Repo, name),
			fmt.Errorf("%w: %s is on %s", ErrAlertElsewhere, req.Alert, open.Repo))
	}

	if kind := open.Alert.Kind; !prompt.CoversAlert(kind) {
		return prompts.Alert{}, false, uierr.New(fmt.Sprintf("“%s” isn't for %s. Pick a prompt that covers them.",
			prompt.Nickname, kind.Plural()), fmt.Errorf("%w: %q isn't for %s", prompts.ErrWrongKind, prompt.Nickname,
			kind.Plural()))
	}

	return open.Alert, true, nil
}

// openAlert reads the open alert with key, refusing, in words the window shows, one that
// isn't open or can't be read.
func (s *Service) openAlert(ctx context.Context, key string) (OpenAlert, error) {
	gone := uierr.New("That alert isn't open any more, or the Security tab is off. Check the Security tab.",
		fmt.Errorf("%w: %s", ErrAlertGone, key))

	if s.alerts == nil {
		return OpenAlert{}, gone
	}

	open, found, err := s.alerts.OpenAlert(ctx, key)

	switch {
	case err != nil:
		return OpenAlert{}, fmt.Errorf("read the security alert %s: %w", key, err)
	case !found:
		return OpenAlert{}, gone
	default:
		return open, nil
	}
}

// recordFix records the fix of a security alert the planned launch p started, through the
// FixRecorder, at at, on a context the call's own cancel never reaches, so the window
// closing meanwhile never stops it. The session has started by then, so a record that fails
// is tried once more, then logged and said in the words it returns, for the launch's notice;
// "" once recorded, and for a launch that fixes no alert.
func (s *Service) recordFix(ctx context.Context, p planned, at time.Time) string {
	if s.fixes == nil || p.alert == nil || p.worktree == nil {
		return ""
	}

	fix := StartedFix{Alert: p.alertKey, Branch: p.worktree.Branch, Worktree: p.plan.Dir, At: at}
	record := context.WithoutCancel(ctx)

	err := s.fixes.RecordFix(record, fix)
	if err != nil {
		err = s.fixes.RecordFix(record, fix)
	}

	if err != nil {
		s.logger.WarnContext(ctx, "could not record the fix of the security alert", "alert", p.alertKey, "error", err)

		return unrecordedFix
	}

	return ""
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
