package secalerts

import "slices"

// The closed sets of the bound shapes, each a named string type whose constants are all
// declared here, in one file, as the bindings generator needs (magex app:bindings).

// Kind is a kind of alert GitHub raises.
type Kind string

// The kinds of alert, in the order the Security tab lists them.
const (
	// KindDependabot is a Dependabot alert: a dependency at a version an advisory covers.
	KindDependabot Kind = "dependabot"

	// KindCodeScanning is a code scanning alert: a finding of a tool, such as CodeQL, in the
	// repository's own code.
	KindCodeScanning Kind = "code-scanning"

	// KindSecretScanning is a secret scanning alert: a secret committed to the repository.
	KindSecretScanning Kind = "secret-scanning"
)

// Kinds returns every kind, in the order the Security tab lists them.
func Kinds() []Kind {
	return []Kind{KindDependabot, KindCodeScanning, KindSecretScanning}
}

// Valid reports whether k is one of the kinds.
func (k Kind) Valid() bool {
	return slices.Contains(Kinds(), k)
}

// Severity is how bad an alert is, on the app's one scale for every kind.
type Severity string

// The severities, worst first.
const (
	SeverityCritical Severity = "critical"
	SeverityHigh     Severity = "high"
	SeverityMedium   Severity = "medium"
	SeverityLow      Severity = "low"
)

// Severities returns every severity, worst first.
func Severities() []Severity {
	return []Severity{SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow}
}

// rank is where s comes among the severities, worst first: 0 for critical.
func (s Severity) rank() int {
	if i := slices.Index(Severities(), s); i >= 0 {
		return i
	}

	return len(Severities())
}

// List is one of the reads the sweep makes of a repository's alerts: one for each kind, and
// the generic secrets' apart from the default secret scanning list.
type List string

// The lists, in the order a sweep reads them.
const (
	ListDependabot     List = "dependabot"
	ListCodeScanning   List = "code-scanning"
	ListSecretScanning List = "secret-scanning"

	// ListGenericSecrets is the secret scanning read of the generic types GitHub's default
	// list leaves out (github.GenericSecretTypes), once a day, while the Generic secrets
	// switch is on.
	ListGenericSecrets List = "generic-secrets"
)

// Lists returns every list, in the order a sweep reads them.
func Lists() []List {
	return []List{ListDependabot, ListCodeScanning, ListSecretScanning, ListGenericSecrets}
}

// Kind is the kind of alert the list holds.
func (l List) Kind() Kind {
	if l == ListGenericSecrets {
		return KindSecretScanning
	}

	return Kind(l)
}

// Capability is whether a list is on for a repository, as far as its reads have said.
type Capability string

// Whether a list is on.
const (
	CapabilityEnabled  Capability = "enabled"
	CapabilityDisabled Capability = "disabled"

	// CapabilityUnknown is a list no read has said of: never read, or read only by reads
	// that couldn't tell.
	CapabilityUnknown Capability = "unknown"
)

// Read is how the last read of a list on a repository went.
type Read string

// How a read went.
const (
	// ReadUnread is a list not read yet.
	ReadUnread Read = "unread"

	// ReadListed is a read GitHub answered with the open alerts, none among them when none
	// are open, or with a 304 that says they are as the last answer listed them.
	ReadListed Read = "listed"

	// ReadDisabled is a read GitHub answered in words that say the list is off there.
	ReadDisabled Read = "disabled"

	// ReadRefused is a read GitHub refused, or answered as if the alerts weren't there, as
	// it does to an account without the rights to see them: what is open there is
	// unknown, never none.
	ReadRefused Read = "refused"

	// ReadNotFound is a Dependabot read of a repository GitHub couldn't resolve.
	ReadNotFound Read = "not-found"

	// ReadNeedsScope is a read GitHub refused for want of a scope the token lacks, which
	// `gh auth refresh -s <scope>` grants.
	ReadNeedsScope Read = "needs-scope"

	// ReadFailed is a read that got no answer it could use: GitHub down, its rate limits,
	// or the network.
	ReadFailed Read = "failed"
)

// readable reports whether r leaves the list's alerts known: listed, or off.
func (r Read) readable() bool {
	return r == ReadUnread || r == ReadListed || r == ReadDisabled
}

// Scope is whether a vulnerable dependency is needed to run the code or only to develop it,
// as GitHub says of a Dependabot alert.
type Scope string

// The scopes.
const (
	ScopeRuntime     Scope = "runtime"
	ScopeDevelopment Scope = "development"

	// ScopeUnknown is an alert GitHub says neither of.
	ScopeUnknown Scope = ""
)

// Validity is whether a leaked secret's provider says it still works.
type Validity string

// The validities GitHub reports.
const (
	ValidityActive   Validity = "active"
	ValidityInactive Validity = "inactive"
	ValidityUnknown  Validity = "unknown"
)

// PullState is where a pull request an alert names stands.
type PullState string

// The states of a pull request.
const (
	PullOpen   PullState = "open"
	PullClosed PullState = "closed"
	PullMerged PullState = "merged"
)

// TargetOf is what a triage target sets aside: a whole card, or one alert.
type TargetOf string

// What a triage target sets aside.
const (
	// TargetCard is a card, every alert on it, and those that join it later.
	TargetCard TargetOf = "card"

	// TargetAlert is one alert on one repository.
	TargetAlert TargetOf = "alert"
)

// Valid reports whether t is one of the targets.
func (t TargetOf) Valid() bool {
	return t == TargetCard || t == TargetAlert
}
