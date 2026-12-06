package devtools

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/securityprefs"
)

// The fleet's history: alerts GitHub closed over the last 30 days, so a trend of them has
// its closings as well as its openings. The app stamps an alert's close when a read of
// GitHub no longer lists it, so the history is played back rather than written: before the
// samples stand in, a Service of its own over their database reads the history's
// repositories once 30 and a half days back, listing every alert of it open then, and once
// on each day from 29 days ago to yesterday, on a clock set to that read's time, each read
// listing what is still open, so each alert is stored closed on its day, as the app would
// have found it. Its alerts are the fleet's Dependabot alerts on npm, Python, and Maven
// packages (no Go advisory's, which the blast radius would read), code scanning alerts, and
// revoked secrets, on the fleet's first repositories, numbered after their open ones, each
// raised within the last 60 days and listed by a read before its close. Nothing closes in
// the last day, so no related pull request reads one as just fixed.

const (
	// fleetClosedShare is how many of the fleet's alerts there are for each one its history
	// closed, and fleetMaxClosed the most it closed.
	fleetClosedShare = 10
	fleetMaxClosed   = 300

	// fleetHistoryRepos is how many of the fleet's repositories, its first, the history's
	// alerts are on, at most. Each read stores each list of each of them in a transaction of
	// its own, so this bounds how long playing the history back takes: about 0.7 to 1.2
	// seconds for its 30 reads on an M1 Max, whatever the size.
	fleetHistoryRepos = 8

	// fleetClosingDays is how many days of the last 30 the history closes alerts on, at
	// most: each from 29 days ago to yesterday.
	fleetClosingDays = 29
)

// sampleHistory is the fleet's history: the times of its reads, in order, the
// repositories they read, and each repository's alerts of each kind, with when each was
// raised and when GitHub closed it.
type sampleHistory struct {
	times      []time.Time
	repos      []repo.Name
	dependabot map[string][]closing[github.DependabotAlert]
	code       map[string][]closing[github.CodeScanningAlert]
	secrets    map[string][]closing[github.SecretScanningAlert]
}

// closing is one alert of the history: what GitHub lists of it while it is open, from when
// it was raised (opened) until it closed.
type closing[T any] struct {
	alert          T
	opened, closed time.Time
}

// openAt are the alerts of list GitHub lists open at t, never nil.
func openAt[T any](list []closing[T], t time.Time) []T {
	out := []T{}

	for _, c := range list {
		if !c.opened.After(t) && t.Before(c.closed) {
			out = append(out, c.alert)
		}
	}

	return out
}

// fleetClosedOf is how many alerts the history of a fleet of size f closed.
func fleetClosedOf(f fleetSize) int {
	return min(f.alerts/fleetClosedShare, fleetMaxClosed)
}

// closingTimes are the history's reads when it closes alerts on n days: the first 30 days
// and a half ago, then one on each of n days spread from 29 days ago to yesterday, each at
// an hour of its own, an hour to eight before that day's time of now.
func (s *sampleSet) closingTimes(n int) []time.Time {
	out := []time.Time{s.ago(30*24*time.Hour + 12*time.Hour)}

	for k := 1; k <= n; k++ {
		days := fleetClosingDays
		if n > 1 {
			days -= (k - 1) * (fleetClosingDays - 1) / (n - 1)
		}

		out = append(out, s.ago(time.Duration(days)*24*time.Hour+time.Duration(1+(k*5)%8)*time.Hour))
	}

	return out
}

// addFleetHistory adds the fleet's history to s, once its open alerts are all in f: its
// alerts in turn on days in turn, the alerts closed on a day each raised before the read
// before it, no earlier than 60 days ago.
func (s *sampleSet) addFleetHistory(f *fleet) {
	count := fleetClosedOf(f.size)
	if count == 0 {
		return
	}

	n := min(fleetClosingDays, count)
	h := &sampleHistory{
		times: s.closingTimes(n), dependabot: map[string][]closing[github.DependabotAlert]{},
		code: map[string][]closing[github.CodeScanningAlert]{}, secrets: map[string][]closing[github.SecretScanningAlert]{},
	}
	repos := min(f.size.repos, fleetHistoryRepos)

	for i := range repos {
		h.repos = append(h.repos, fleetRepo(i))
	}

	oldest := s.ago(fleetRaisedHours * time.Hour)
	rules, types := fleetRules(), fleetSecretTypes()
	advisories := 0

	for x := range count {
		k := 1 + x%n
		before := h.times[k-1]
		opened := before.Add(-time.Duration((x*13)%int(before.Sub(oldest)/time.Hour)) * time.Hour)
		at := closingAt{opened: opened, closed: h.times[k], raised: s.now.Sub(opened)}
		i := (x * 11) % repos

		switch x % 10 {
		case 7, 8:
			rule := rules[x%len(rules)]
			r := fleetRepo(i)
			alert := s.rule(r, f.next("code", i, fleetCodeBase), at.raised, rule.id, rule.name, rule.severity, rule.path,
				10+(x*7)%400, rule.message)
			h.code[r.Key()] = append(h.code[r.Key()], closingOf(at, alert))
		case 9:
			typ := types[x%len(types)]
			r := fleetRepo(i)
			alert := s.secret(r, f.next("secret", i, fleetSecretBase), at.raised, typ[0], typ[1],
				"config/settings-"+strconv.Itoa(x%9)+".env", 1+x%40, "inactive")
			h.secrets[r.Key()] = append(h.secrets[r.Key()], closingOf(at, alert))
		default:
			s.closeAdvisory(f, h, i, repos, advisories, at)
			advisories++
		}
	}

	s.history = h
}

// closingAt is when an alert of the history was raised, how long before the samples go in
// that was, and when it closed.
type closingAt struct {
	opened, closed time.Time
	raised         time.Duration
}

// closingOf is alert as the history holds it, raised and closed at c.
func closingOf[T any](c closingAt, alert T) closing[T] {
	return closing[T]{alert: alert, opened: c.opened, closed: c.closed}
}

// closeAdvisory adds the history's n-th Dependabot alert, raised and closed at c, of one of
// the fleet's advisories on an npm, Python, or Maven package in turn, on the first of the
// history's repositories from i on, of the repos it reads, that holds no alert of it open or
// closed. An advisory no repository is free of is skipped.
func (s *sampleSet) closeAdvisory(f *fleet, h *sampleHistory, i, repos, n int, c closingAt) {
	adv := fleetAdvisoryOf(10*(n/6) + 4 + n%6)

	for step := range repos {
		at := (i + step) % repos
		r := fleetRepo(at)

		if hasAdvisory(f.dependabot[at], adv.ghsa) || closedHere(h.dependabot[r.Key()], adv.ghsa) {
			continue
		}

		alert := s.advisory(r, f.next("dependabot", at, fleetDependabotBase), c.raised, adv.ghsa, adv.severity, adv.pkg,
			adv.ecosystem, adv.summary, adv.vulnerable, adv.patched, adv.requires)
		alert.ManifestPath = adv.manifestOn(at)
		h.dependabot[r.Key()] = append(h.dependabot[r.Key()], closingOf(c, alert))

		return
	}
}

// closedHere reports whether the history already holds an alert of the advisory ghsa
// among list.
func closedHere(list []closing[github.DependabotAlert], ghsa string) bool {
	for _, c := range list {
		if c.alert.GHSA == ghsa {
			return true
		}
	}

	return false
}

// replayHistory plays the fleet's history back into db, the samples' database, before
// they stand in: a Service of its own over db, on a clock set to each of the history's
// reads in turn, reads the history's repositories then, so each alert is stored closed at
// the read that no longer lists it. None reads anything of the samples' own: their reads,
// as they stand in, find the rest.
func (s *sampleSet) replayHistory(ctx context.Context, db *sql.DB) error {
	h := s.history
	if h == nil {
		return nil
	}

	at := &replayClock{}
	svc := secalerts.NewService(secalerts.Config{
		Pool: db, GitHub: historyGitHub{history: h, clock: at}, Repos: historyRepos{history: h}, Settings: replaySwitch{},
		Clock: at,
	})

	for _, t := range h.times {
		at.set(t)

		if _, err := svc.CheckNow(ctx); err != nil {
			return fmt.Errorf("play the sample alerts' history back: %w", err)
		}
	}

	return nil
}

// replayClock is the history's clock, at the read under way.
type replayClock struct {
	at atomic.Int64
}

// Now is the time of the read under way.
func (c *replayClock) Now() time.Time {
	return time.Unix(0, c.at.Load()).UTC()
}

// set has the clock tell t.
func (c *replayClock) set(t time.Time) {
	c.at.Store(t.UnixNano())
}

// replaySwitch has Security alerts (beta) on for the history's reads.
type replaySwitch struct{}

// Security is the settings, the switch on.
func (replaySwitch) Security(context.Context) (securityprefs.Config, error) {
	cfg := securityprefs.Defaults()
	cfg.Enabled = true

	return cfg, nil
}

// historyRepos is the history's repositories, all cloned (secalerts.Repos).
type historyRepos struct {
	history *sampleHistory
}

// Clones lists them.
func (r historyRepos) Clones(context.Context) (secalerts.Clones, error) {
	return secalerts.Clones{Repos: append([]repo.Name{}, r.history.repos...), Complete: true}, nil
}

// RepoRules pins and mutes none.
func (historyRepos) RepoRules(context.Context) (reporules.Rules, error) {
	return reporules.Rules{Pinned: []string{}, Muted: []string{}}, nil
}

// historyGitHub answers the history's reads with what GitHub listed open at the clock's
// time, asking GitHub nothing (secalerts.GitHub).
type historyGitHub struct {
	history *sampleHistory
	clock   *replayClock
}

// SecurityAlerts answers each repository's Dependabot read.
func (g historyGitHub) SecurityAlerts(
	_ context.Context, repos []repo.Name, _ map[string][]string, _ map[string][]int,
) (map[string]github.RepoAlerts, error) {
	now := g.clock.Now()
	out := make(map[string]github.RepoAlerts, len(repos))

	for _, r := range repos {
		alerts := openAt(g.history.dependabot[r.Key()], now)
		out[r.Key()] = github.RepoAlerts{
			Repo: r, Read: github.AlertsListed, Enabled: github.AlertsTurnedOn, DefaultBranchOID: sampleCommit,
			ViewerPermission: "ADMIN", Alerts: alerts, Open: len(alerts), FixPulls: map[string]github.AlertPull{},
			Pulls: map[int]github.AlertPull{},
		}
	}

	return out, nil
}

// AdvisoryRanges knows none: the history holds no Go advisory.
func (historyGitHub) AdvisoryRanges(_ context.Context, ghsas []string) (map[string]github.AdvisoryRanges, error) {
	out := make(map[string]github.AdvisoryRanges, len(ghsas))

	for _, ghsa := range ghsas {
		out[ghsa] = github.AdvisoryRanges{GHSA: ghsa, Ranges: []github.AdvisoryRange{}}
	}

	return out, nil
}

// CodeScanningAlerts answers r's code scanning read.
func (g historyGitHub) CodeScanningAlerts(_ context.Context, r repo.Name, _ string) (*github.AlertList[github.CodeScanningAlert], error) {
	return &github.AlertList[github.CodeScanningAlert]{
		Alerts: openAt(g.history.code[r.Key()], g.clock.Now()), ETag: `W/"history"`,
	}, nil
}

// SecretScanningAlerts answers r's secret scanning read: none of the generic types.
func (g historyGitHub) SecretScanningAlerts(
	_ context.Context, r repo.Name, _ string, types ...string,
) (*github.AlertList[github.SecretScanningAlert], error) {
	if len(types) > 0 {
		return &github.AlertList[github.SecretScanningAlert]{Alerts: []github.SecretScanningAlert{}, ETag: `W/"history"`}, nil
	}

	return &github.AlertList[github.SecretScanningAlert]{
		Alerts: openAt(g.history.secrets[r.Key()], g.clock.Now()), ETag: `W/"history"`,
	}, nil
}
