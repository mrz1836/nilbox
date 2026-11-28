package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mrz1836/nilbox/internal/budget"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/localrepos"
	prefsstore "github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/settings"
)

// secalertsGitHub reads the Security tab's alerts through the shared client's security
// reads, borrowing the token as the other reads do (secalerts.GitHub). With no token at all,
// as when signed out, nothing is asked, and the error is secalerts.ErrSignedOut, as it is
// for a token GitHub refuses.
type secalertsGitHub struct {
	tokens github.Tokens
	client *github.Client
}

// SecurityAlerts reads Dependabot's alerts of repos, with the pull requests of fixBranches.
func (g secalertsGitHub) SecurityAlerts(
	ctx context.Context, repos []repo.Name, fixBranches map[string][]string,
) (map[string]github.RepoAlerts, error) {
	got, err := github.WithToken(ctx, g.tokens, func(tok github.Token) (map[string]github.RepoAlerts, error) {
		return g.client.SecurityAlerts(ctx, tok, repos, fixBranches)
	})

	return got, securitySignedOut(err)
}

// CodeScanningAlerts reads r's open code scanning alerts, conditional on etag.
func (g secalertsGitHub) CodeScanningAlerts(
	ctx context.Context, r repo.Name, etag string,
) (*github.AlertList[github.CodeScanningAlert], error) {
	got, err := github.WithToken(ctx, g.tokens, func(tok github.Token) (*github.AlertList[github.CodeScanningAlert], error) {
		return g.client.CodeScanningAlerts(ctx, tok, r, etag)
	})

	return got, securitySignedOut(err)
}

// SecretScanningAlerts reads r's open secret scanning alerts of types, GitHub's default list
// for none, conditional on etag.
func (g secalertsGitHub) SecretScanningAlerts(
	ctx context.Context, r repo.Name, etag string, types ...string,
) (*github.AlertList[github.SecretScanningAlert], error) {
	got, err := github.WithToken(ctx, g.tokens, func(tok github.Token) (*github.AlertList[github.SecretScanningAlert], error) {
		return g.client.SecretScanningAlerts(ctx, tok, r, etag, types...)
	})

	return got, securitySignedOut(err)
}

// securitySignedOut wraps err, when it says no token could be lent, or GitHub refused the
// token even after it was borrowed again (github.WithToken), as secalerts.ErrSignedOut, so
// the sweep stops there rather than recording every read as failed.
func securitySignedOut(err error) error {
	if errors.Is(err, github.ErrNotLoggedIn) || errors.Is(err, github.ErrGHNotFound) || github.IsBadCredentials(err) {
		return fmt.Errorf("%w: %w", secalerts.ErrSignedOut, err)
	}

	return err
}

// secalertsRepos tells the sweep which repositories it reads (secalerts.Repos): the clones
// in the repository locations the settings name whose origin is on GitHub, read with the
// read-only remote lookup Release and Deps read them with, and the pinned and muted
// repositories and orgs, as stored.
type secalertsRepos struct {
	settings *settings.Service
	home     string
	git      execpath.Runner
	reader   *localrepos.Reader
	prefs    *prefsstore.Store
}

// Clones lists the clones whose origin is on GitHub, complete unless a location other than
// the clone root couldn't be read.
func (r secalertsRepos) Clones(ctx context.Context) (secalerts.Clones, error) {
	roots, err := releaseClones{settings: r.settings, home: r.home, reader: r.reader}.Roots(ctx)
	if err != nil {
		return secalerts.Clones{}, err
	}

	listed, err := roots.Clones(ctx)
	if err != nil {
		return secalerts.Clones{}, fmt.Errorf("list the clones: %w", err)
	}

	found, err := localrepos.Scan(ctx, listed.Dirs, r.git)
	if err != nil {
		return secalerts.Clones{}, fmt.Errorf("read the clones' remotes: %w", err)
	}

	out := secalerts.Clones{Repos: make([]repo.Name, 0, len(found)), Complete: len(listed.Skipped) == 0}

	for _, clone := range found {
		if origin, onGitHub := clone.Remotes["origin"]; onGitHub {
			out.Repos = append(out.Repos, origin)
		}
	}

	return out, nil
}

// RepoRules returns the pinned and muted repositories and orgs, as stored.
func (r secalertsRepos) RepoRules(ctx context.Context) (reporules.Rules, error) {
	return releaseRules{prefs: r.prefs}.RepoRules(ctx)
}

// securitySettings reads the Security tab's settings settings writes (secalerts.Settings).
type securitySettings struct {
	prefs *prefsstore.Store
}

// Security returns the settings as stored.
func (s securitySettings) Security(ctx context.Context) (securityprefs.Config, error) {
	stored, err := s.prefs.GetMany(ctx, securityprefs.Keys()...)
	if err != nil {
		return securityprefs.Config{}, fmt.Errorf("read the Security tab's settings: %w", err)
	}

	return securityprefs.Decode(stored), nil
}

// secalertsBudget says when the sweep's REST reads wait (secalerts.Budget): while the REST
// budget, in the window the gauge shows, is down to the reserve the edits keep
// (budget.Reserve, a hundredth of it), until it refills.
type secalertsBudget struct {
	budget *budget.Service
	clock  clock.Clock
}

// RESTHeld reports whether the REST budget is down to its reserve, and when it refills.
func (b secalertsBudget) RESTHeld(ctx context.Context) (time.Time, bool) {
	core := b.budget.Gauge(ctx).Core
	if !core.Known || core.Remaining > budget.Reserve(core.Limit) {
		return time.Time{}, false
	}

	resetAt, err := time.Parse(time.RFC3339, core.ResetAt)
	if err != nil || !resetAt.After(clock.Or(b.clock).Now()) {
		return time.Time{}, false
	}

	return resetAt, true
}
