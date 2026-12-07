package secalerts

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash"
	"maps"
	"slices"
	"time"

	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/securityprefs"
)

// A key names what a view, or the chips, are built from (cache.go): a SHA-256 of every input
// as it was read, before any of it is decoded, each part written with its length and every
// list with its count, so two different inputs never write the same bytes. The reads leave
// out what every sweep moves and nothing shown reads: when an alert was last seen, and when
// each list was read.

// hashFlushAt is how much a keyHash gathers before it hands it to the hash, so the hash takes
// a few large writes rather than one per field.
const hashFlushAt = 32 << 10

// keyHash writes the inputs of a key into a SHA-256.
type keyHash struct {
	h   hash.Hash
	buf []byte
}

// newKeyHash returns an empty keyHash.
func newKeyHash() *keyHash {
	return &keyHash{h: sha256.New(), buf: make([]byte, 0, hashFlushAt+256)}
}

// sum is the key of what was written, in hex.
func (k *keyHash) sum() string {
	k.flush()

	return hex.EncodeToString(k.h.Sum(nil))
}

// flush hands what k gathered to the hash.
func (k *keyHash) flush() {
	if len(k.buf) > 0 {
		_, _ = k.h.Write(k.buf) // a hash.Hash never fails a write
		k.buf = k.buf[:0]
	}
}

// grew flushes k once it has gathered hashFlushAt.
func (k *keyHash) grew() {
	if len(k.buf) >= hashFlushAt {
		k.flush()
	}
}

// num writes n, as a varint, which says where it ends.
func (k *keyHash) num(n int64) {
	k.buf = binary.AppendVarint(k.buf, n)
	k.grew()
}

// count writes n, as an unsigned varint.
func (k *keyHash) count(n uint64) {
	k.buf = binary.AppendUvarint(k.buf, n)
	k.grew()
}

// str writes s, with its length.
func (k *keyHash) str(s string) {
	k.num(int64(len(s)))
	k.buf = append(k.buf, s...)
	k.grew()
}

// flag writes b.
func (k *keyHash) flag(b bool) {
	if b {
		k.num(1)
	} else {
		k.num(0)
	}
}

// at writes t, to the nanosecond, the zero time apart from every other.
func (k *keyHash) at(t time.Time) {
	k.flag(t.IsZero())

	if !t.IsZero() {
		k.num(t.UnixNano())
	}
}

// maybeAt writes t, nil apart from every time.
func (k *keyHash) maybeAt(t *time.Time) {
	k.flag(t == nil)

	if t != nil {
		k.at(*t)
	}
}

// maybeStr writes s, nil apart from every string.
func (k *keyHash) maybeStr(s *string) {
	k.flag(s == nil)

	if s != nil {
		k.str(*s)
	}
}

// part starts a part of the key, named, with how many items it holds.
func (k *keyHash) part(name string, items int) {
	k.str(name)
	k.num(int64(items))
}

// settings writes the Security tab's settings.
func (k *keyHash) settings(cfg securityprefs.Config) {
	k.part("settings", 3)
	k.flag(cfg.Enabled)
	k.num(int64(cfg.SweepInterval))
	k.flag(cfg.GenericSecrets)
}

// rules writes the pinned and muted repositories and orgs, in their order.
func (k *keyHash) rules(r reporules.Rules) {
	k.part("pinned", len(r.Pinned))

	for _, t := range r.Pinned {
		k.str(t)
	}

	k.part("muted", len(r.Muted))

	for _, t := range r.Muted {
		k.str(t)
	}
}

// viewPrefs writes the tab's own choices the view is built in: its order and its lens.
func (k *keyHash) viewPrefs(p viewPrefs) {
	k.part("view", 2)
	k.str(p.Order)
	k.str(p.Lens)
}

// shownRows writes the open alerts as ListShownAlerts lists them.
func (k *keyHash) shownRows(rows []queries.ListShownAlertsRow) {
	k.part("alerts", len(rows))

	for _, r := range rows {
		k.alertRow(r)
	}
}

// closedRows writes the closed alerts as ListClosedAlertsSince lists them.
func (k *keyHash) closedRows(rows []queries.ListClosedAlertsSinceRow) {
	k.part("closed", len(rows))

	for _, r := range rows {
		k.alertRow(queries.ListShownAlertsRow(r))
	}
}

// alertRow writes one stored alert, as either list lists it.
func (k *keyHash) alertRow(r queries.ListShownAlertsRow) {
	k.str(r.RepoOwner)
	k.str(r.RepoName)
	k.str(r.Kind)
	k.num(r.Number)
	k.str(r.Severity)
	k.str(r.GroupKey)
	k.str(r.Fields)
	k.maybeStr(r.DependabotPR)
	k.maybeStr(r.DependabotError)
	k.str(r.HtmlURL)
	k.maybeAt(r.CreatedAt)
	k.maybeAt(r.UpdatedAt)
	k.at(r.FirstSeenAt)
}

// capRows writes what the view reads of each repository's lists (ListViewCaps).
func (k *keyHash) capRows(rows []queries.ListViewCapsRow) {
	k.part("caps", len(rows))

	for _, r := range rows {
		k.str(r.RepoOwner)
		k.str(r.RepoName)
		k.str(r.List)
		k.str(r.Capability)
		k.str(r.Read)
		k.str(r.Problem)
		k.flag(r.Truncated)
		k.flag(r.Cloned)
		k.str(r.ViewerPermission)
		k.str(r.DefaultOID)
		k.flag(r.Archived)
	}
}

// triageRows writes the user's triage.
func (k *keyHash) triageRows(rows []queries.SecurityTriage) {
	k.part("triage", len(rows))

	for _, r := range rows {
		k.str(r.Target)
		k.str(r.Key)
		k.maybeAt(r.SnoozedUntil)
		k.maybeAt(r.DismissedAt)
		k.str(r.Alerts)
		k.at(r.UpdatedAt)
	}
}

// fixRows writes the fixes launched, named.
func (k *keyHash) fixRows(name string, rows []queries.SecurityFix) {
	k.part(name, len(rows))

	for _, r := range rows {
		k.num(r.ID)
		k.str(r.Kind)
		k.str(r.GroupKey)
		k.str(r.RepoOwner)
		k.str(r.RepoName)
		k.num(r.AlertNumber)
		k.str(r.TaskBranch)
		k.str(r.Worktree)
		k.at(r.LaunchedAt)
		k.num(r.PRNumber)
		k.str(r.PRState)
		k.maybeAt(r.MergedAt)
		k.maybeAt(r.PRClosedAt)
		k.maybeAt(r.ClosedAt)
		k.str(r.PRChecks)
		k.str(r.PRReview)
	}
}

// claimRows writes the claims of the batches launched, named.
func (k *keyHash) claimRows(name string, rows []queries.SecurityFixClaim) {
	k.part(name, len(rows))

	for _, r := range rows {
		k.num(r.ID)
		k.num(r.FixID)
		k.str(r.RepoOwner)
		k.str(r.RepoName)
		k.str(r.Kind)
		k.flag(r.AlertNumber == nil)

		if r.AlertNumber != nil {
			k.num(*r.AlertNumber)
		}

		k.str(r.UnitKey)
		k.at(r.ClaimedAt)
		k.maybeAt(r.DoneAt)
		k.maybeAt(r.ReleasedAt)
		k.str(r.Reason)
	}
}

// mergeRows writes the related merges recorded.
func (k *keyHash) mergeRows(rows []queries.SecurityMerge) {
	k.part("merges", len(rows))

	for _, r := range rows {
		k.str(r.RepoOwner)
		k.str(r.RepoName)
		k.num(r.Number)
		k.maybeAt(r.MergedAt)
		k.at(r.SeenAt)
		k.str(r.Pull)
		k.str(r.Cards)
	}
}

// advisoryRows writes the advisories' ranges kept.
func (k *keyHash) advisoryRows(rows []queries.SecurityAdvisory) {
	k.part("advisories", len(rows))

	for _, r := range rows {
		k.str(r.Ghsa)
		k.flag(r.Found)
		k.str(r.Ranges)
		k.flag(r.Truncated)
		k.at(r.ReadAt)
	}
}

// pulls writes the inbox's pull requests, in the inbox's order.
func (k *keyHash) pulls(pulls []InboxPull) {
	k.part("pulls", len(pulls))

	for _, p := range pulls {
		k.num(p.ItemID)
		k.str(p.Repo.Owner)
		k.str(p.Repo.Repo)
		k.num(int64(p.Number))
		k.str(p.Title)
		k.str(p.URL)
		k.str(p.Branch)
		k.str(p.Checks)
		k.str(p.Review)
		k.str(p.MergeBot)
		k.flag(p.AutoMerge)
		k.flag(p.IsCrossRepository)
	}
}

// sessions writes the agent sessions, in the list's order.
func (k *keyHash) sessions(list []AgentSession) {
	k.part("sessions", len(list))

	for _, s := range list {
		k.str(s.ID)
		k.str(string(s.Agent))
		k.num(s.ItemID)
		k.str(s.Repo.Owner)
		k.str(s.Repo.Repo)
		k.num(int64(s.Number))
		k.str(s.Dir)
		k.str(s.Prompt)
		k.at(s.LaunchedAt)
		k.flag(s.Active)
		k.flag(s.NeedsYou)
		k.flag(s.Ended)
		k.at(s.Since)
		k.flag(s.CanFocus)
	}
}

// routines writes what Autopilot does on each item, by item.
func (k *keyHash) routines(on map[int64]RoutineOn) {
	k.part("routines", len(on))

	for _, id := range slices.Sorted(maps.Keys(on)) {
		r := on[id]
		k.num(id)
		k.num(r.RoutineID)
		k.str(r.Routine)
		k.str(r.Next)
	}
}
