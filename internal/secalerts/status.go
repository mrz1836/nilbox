package secalerts

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// Status is how the sweep stands, for the Security tab's header and Settings: whether it is
// on, when it last read, what it learned of each list, and what it couldn't read. Every
// list is never nil.
type Status struct {
	// Enabled is the switch: off, the rest is empty.
	Enabled bool `json:"enabled"`

	// Sweeping reports a sweep reading now, or asked for at once and about to: the one the
	// switch asks for as it turns on, or as the user's own alerts come back from sample ones.
	Sweeping bool `json:"sweeping"`

	// SweptAt is when the last sweep read, as RFC 3339, "" before the first. Error is what
	// stopped it from reading all it meant to, in words, "" when nothing did.
	SweptAt string `json:"sweptAt"`
	Error   string `json:"error"`

	// Repos is how many repositories the sweep reads, and Open how many open alerts they
	// have, set aside or not.
	Repos int `json:"repos"`
	Open  int `json:"open"`

	// Summary is what the sweeps learned, in one sentence or two, as the switch turned on
	// says it: "Dependabot alerts on 94 of 99 repositories, code scanning on 79, secret
	// scanning on 61. Nothing open." Learned is its first sentence alone, what the sweeps
	// can read, without the alerts open, set aside or not. Both are "" before a sweep has
	// read.
	Summary string `json:"summary"`
	Learned string `json:"learned"`

	// Lists are what the sweeps learned of each list, in the order they read them.
	Lists []ListStatus `json:"lists"`

	// Unreadable are the repositories' lists the last read couldn't list: refused, not
	// found, refused for want of a scope, or failed, by repository and list. Their rows
	// show the alerts last listed, never none.
	Unreadable []Unreadable `json:"unreadable"`

	// Scopes are the kinds turned off for want of a scope, with the command that grants
	// one, by kind.
	Scopes []ScopeProblem `json:"scopes"`

	// HeldUntil is when the REST budget the code and secret scanning reads waited for
	// refills, as RFC 3339, "" when the last sweep waited for none.
	HeldUntil string `json:"heldUntil"`
}

// ListStatus is what the sweeps learned of one list across the repositories they read:
// how many have it on, off, and not known, and how many the last read couldn't list.
type ListStatus struct {
	List       List `json:"list"`
	Enabled    int  `json:"enabled"`
	Disabled   int  `json:"disabled"`
	Unknown    int  `json:"unknown"`
	Unreadable int  `json:"unreadable"`
}

// Unreadable is one repository's list the last read couldn't list, how it went, and
// GitHub's words.
type Unreadable struct {
	Owner   string `json:"owner"`
	Name    string `json:"name"`
	List    List   `json:"list"`
	Read    Read   `json:"read"`
	Problem string `json:"problem"`
}

// ScopeProblem is a kind turned off because GitHub refused a read of it for want of a
// scope: the scopes it takes the read with, any one of them, the command that grants the
// one to ask for, and GitHub's words. Check now asks again once it is granted.
type ScopeProblem struct {
	Kind    Kind     `json:"kind"`
	Scopes  []string `json:"scopes"`
	Command string   `json:"command"`
	Problem string   `json:"problem"`
}

// Status returns how the sweep stands. It asks GitHub nothing.
func (s *Service) Status(ctx context.Context) (Status, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	return s.status(ctx)
}

// status is Status, with s.swap held to read.
func (s *Service) status(ctx context.Context) (Status, error) {
	out := emptyStatus()

	cfg, err := s.settings.Security(ctx)
	if err != nil {
		return out, fmt.Errorf("read the Security tab's settings: %w", err)
	}

	if !cfg.Enabled {
		return out, nil
	}

	out.Enabled = true

	caps, err := s.listCaps(ctx)
	if err != nil {
		return out, err
	}

	_, n, err := s.view(ctx)
	if err != nil {
		return out, err
	}

	s.mu.Lock()
	swept, sweepErr, heldUntil, pending := s.swept, s.sweepErr, s.heldUntil, s.pending
	s.mu.Unlock()

	out.Sweeping = len(s.running) > 0 || pending
	out.Error = uierr.Message(sweepErr)
	out.Open = n.open
	out.HeldUntil = zeroOrFormat(heldUntil)

	describeCaps(&out, caps, cfg.GenericSecrets)

	if swept.IsZero() {
		swept = lastRead(caps)
	}

	if !swept.IsZero() {
		out.SweptAt = clock.Format(swept)
		out.Learned = learned(out)
		out.Summary = summary(out)
	}

	return out, nil
}

// CheckNow sweeps at once, every list again, those GitHub said are off and those refused
// for want of a scope included, and returns the status it leaves. One already running is
// waited for first. While the switch is off it reads nothing. One that takes the slot
// before the sweep the switch turned on asked for is that sweep, all it finds summed up,
// and no other follows it.
func (s *Service) CheckNow(ctx context.Context) (Status, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	if err := s.sweep(ctx, true); err != nil && ctx.Err() == nil {
		s.logger.WarnContext(ctx, "a security alerts check didn't read everything", "error", err)
	}

	return s.status(ctx)
}

// emptyStatus is the status with every list empty.
func emptyStatus() Status {
	return Status{Lists: []ListStatus{}, Unreadable: []Unreadable{}, Scopes: []ScopeProblem{}}
}

// describeCaps fills in out's repositories, lists, unreadable lists, and scope problems
// from caps, the generic secrets' only while generic is on.
func describeCaps(out *Status, caps map[capKey]capRow, generic bool) {
	repos := map[string]bool{}
	byList := map[List]*ListStatus{}
	scopes := map[Kind]*ScopeProblem{}

	for _, l := range shownLists(generic) {
		byList[l] = &ListStatus{List: l}
	}

	for _, key := range slices.SortedFunc(maps.Keys(caps), compareCapKeys) {
		c := caps[key]
		repos[key.repo] = true

		if st, ok := byList[c.list]; ok && countCap(st, c) {
			out.Unreadable = append(out.Unreadable, Unreadable{
				Owner: c.repo.Owner, Name: c.repo.Repo, List: c.list, Read: c.read, Problem: c.problem,
			})

			noteScope(scopes, c)
		}
	}

	out.Repos = len(repos)

	for _, l := range shownLists(generic) {
		out.Lists = append(out.Lists, *byList[l])
	}

	for _, k := range Kinds() {
		if p, ok := scopes[k]; ok {
			p.Command = refreshCommand(p.Scopes)
			out.Scopes = append(out.Scopes, *p)
		}
	}
}

// shownLists are the lists the status describes, in order: every one, but the generic
// secrets' while generic is off.
func shownLists(generic bool) []List {
	return slices.DeleteFunc(Lists(), func(l List) bool { return l == ListGenericSecrets && !generic })
}

// countCap counts c, one repository's row, in st, its list's, and reports whether its last
// read couldn't list.
func countCap(st *ListStatus, c capRow) (unreadable bool) {
	switch c.capability {
	case CapabilityEnabled:
		st.Enabled++
	case CapabilityDisabled:
		st.Disabled++
	case CapabilityUnknown:
		st.Unknown++
	}

	if c.read.readable() {
		return false
	}

	st.Unreadable++

	return true
}

// noteScope adds c, when GitHub refused its list for want of a scope, to its kind's
// problem.
func noteScope(scopes map[Kind]*ScopeProblem, c capRow) {
	if c.read != ReadNeedsScope {
		return
	}

	kind := c.list.Kind()

	p, ok := scopes[kind]
	if !ok {
		p = &ScopeProblem{Kind: kind, Scopes: []string{}, Problem: c.problem}
		scopes[kind] = p
	}

	for _, scope := range c.scopes {
		if !slices.Contains(p.Scopes, scope) {
			p.Scopes = append(p.Scopes, scope)
		}
	}
}

// refreshCommand is the command that grants the one of scopes to ask for: security_events
// when GitHub takes the read with it, the narrowest, else the first.
func refreshCommand(scopes []string) string {
	scope := "repo"

	switch {
	case slices.Contains(scopes, "security_events"):
		scope = "security_events"
	case len(scopes) > 0:
		scope = scopes[0]
	}

	return textutil.ShellWord("gh") + " auth refresh -s " + textutil.ShellWord(scope)
}

// summary is what the sweeps learned, as the switch turned on says it: what they can read
// (learned), then the alerts open.
func summary(st Status) string {
	if st.Repos == 0 {
		return learned(st)
	}

	switch st.Open {
	case 0:
		return learned(st) + " Nothing open."
	case 1:
		return learned(st) + " 1 alert open."
	default:
		return learned(st) + fmt.Sprintf(" %d alerts open.", st.Open)
	}
}

// learned is what the sweeps can read: each kind of alert on how many of the repositories
// they read.
func learned(st Status) string {
	if st.Repos == 0 {
		return "There are no repositories to read: none of your clones is on GitHub, and none is pinned."
	}

	on := map[List]int{}
	for _, l := range st.Lists {
		on[l.List] = l.Enabled
	}

	repos := "repositories"
	if st.Repos == 1 {
		repos = "repository"
	}

	return fmt.Sprintf("Dependabot alerts on %d of %d %s, code scanning on %d, secret scanning on %d.",
		on[ListDependabot], st.Repos, repos, on[ListCodeScanning], on[ListSecretScanning])
}

// lastRead is when the newest read of caps was, zero for none.
func lastRead(caps map[capKey]capRow) time.Time {
	var out time.Time

	for _, c := range caps {
		if c.readAt != nil && c.readAt.After(out) {
			out = *c.readAt
		}
	}

	return out
}

// compareCapKeys orders rows by repository, then by list.
func compareCapKeys(a, b capKey) int {
	if c := strings.Compare(a.repo, b.repo); c != 0 {
		return c
	}

	return slices.Index(Lists(), a.list) - slices.Index(Lists(), b.list)
}

// zeroOrFormat is t as RFC 3339, "" for the zero time.
func zeroOrFormat(t time.Time) string {
	if t.IsZero() {
		return ""
	}

	return clock.Format(t)
}
