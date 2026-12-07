package prompts

import (
	"slices"
	"strconv"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/textutil"
)

// AlertKind is a kind of security alert a prompt for security alerts covers, named as the
// Security tab names it (secalerts.Kind): a Dependabot alert, a code scanning alert, or a
// leaked secret, the generic secrets among them. All its constants are declared here, in one
// file, as the bindings generator needs.
type AlertKind string

// The kinds of security alert, in the order the Security tab lists them.
const (
	// AlertDependabot is a Dependabot alert: a dependency at a version an advisory covers.
	AlertDependabot AlertKind = "dependabot"

	// AlertCodeScanning is a code scanning alert: a finding of a tool, such as CodeQL, in the
	// repository's own code.
	AlertCodeScanning AlertKind = "code-scanning"

	// AlertSecretScanning is a secret scanning alert: a secret committed to the repository.
	AlertSecretScanning AlertKind = "secret-scanning"
)

// Text limits for an alert's values in a prompt.
const (
	// maxAlertMessageRunes caps what a code scanning tool said of an alert.
	maxAlertMessageRunes = 300

	// maxAlertTextRunes caps every other text of an alert's: a package, a range, a path.
	maxAlertTextRunes = 200
)

// AlertKinds returns every kind of security alert, in the order the Security tab lists
// them.
func AlertKinds() []AlertKind {
	return []AlertKind{AlertDependabot, AlertCodeScanning, AlertSecretScanning}
}

// Valid reports whether k is one of the kinds.
func (k AlertKind) Valid() bool {
	return slices.Contains(AlertKinds(), k)
}

// Plural names the kind in a sentence, in the plural, as in "code scanning alerts".
func (k AlertKind) Plural() string {
	switch k {
	case AlertDependabot:
		return "Dependabot alerts"
	case AlertCodeScanning:
		return "code scanning alerts"
	case AlertSecretScanning:
		return "leaked secrets"
	default:
		return "security alerts"
	}
}

// slot is the library's default prompt for the kind's alerts.
func (k AlertKind) slot() DefaultSlot {
	switch k {
	case AlertDependabot:
		return DefaultSlotAlertDependabot
	case AlertCodeScanning:
		return DefaultSlotAlertCodeScanning
	case AlertSecretScanning:
		return DefaultSlotAlertSecretScanning
	default:
		return DefaultSlotAlertDependabot
	}
}

// cleanAlertKinds returns the kinds among kinds this build knows, each once, in the order
// AlertKinds lists them; never nil.
func cleanAlertKinds(kinds []AlertKind) []AlertKind {
	out := []AlertKind{}

	for _, k := range AlertKinds() {
		if slices.Contains(kinds, k) {
			out = append(out, k)
		}
	}

	return out
}

// alertKindsWords names kinds in a sentence, as in "Dependabot alerts and leaked secrets".
func alertKindsWords(kinds []AlertKind) string {
	words := make([]string, 0, len(kinds))
	for _, k := range kinds {
		words = append(words, k.Plural())
	}

	return textutil.Series(words)
}

// Alert is the security alert a launch of a prompt for security alerts fills it in for: its
// kind and what GitHub says of it, each value plain text, a kind's own empty for the other
// kinds. It never holds a secret: GitHub is asked to leave the value out, so the app never
// has it.
type Alert struct {
	// Kind is the kind of alert.
	Kind AlertKind

	// URL is the alert's page on GitHub, and Severity how bad it is, on the Security tab's
	// one scale: critical, high, medium, or low.
	URL      string
	Severity string

	// A Dependabot alert's advisory (its GHSA ID), its CVEs separated by commas, the package
	// and its ecosystem, the versions the advisory covers and the first patched one, the
	// manifest the alert names, and the version the manifest requires.
	Advisory        string
	CVE             string
	Package         string
	Ecosystem       string
	VulnerableRange string
	PatchedVersion  string
	ManifestPath    string
	Requires        string

	// NoAlert reports a Dependabot fix with no alert behind it: GitHub shows none of the
	// advisory on the repository (its Dependabot alerts off, or not raised yet), but the
	// clone's ManifestPath requires a version the advisory covers. URL is then the
	// advisory's page, and no alert closes once the fix is in.
	NoAlert bool

	// A code scanning alert's rule and the tool that raised it, and what the tool said.
	Rule    string
	Tool    string
	Message string

	// Location is where a code scanning alert's newest instance is, or where GitHub first
	// found a secret, as AlertLocation writes it; "" for nowhere in a file.
	Location string

	// A secret scanning alert's type, as GitHub names it for people, and who issued the
	// secret, where it is revoked, when the app knows that from its type.
	SecretType string
	Provider   string
}

// AlertLocation writes where in a repository an alert points: the file, then its line or
// its lines, as in "cmd/app/main.go:12-14"; the file alone without a line, and "" without
// a file.
func AlertLocation(path string, startLine, endLine int) string {
	switch {
	case path == "":
		return ""
	case startLine <= 0:
		return path
	case endLine > startLine:
		return path + ":" + strconv.Itoa(startLine) + "-" + strconv.Itoa(endLine)
	default:
		return path + ":" + strconv.Itoa(startLine)
	}
}

// AlertData returns the data a fix of alert on the repository name fills a prompt with: the
// repository's names, its default branch, and the clone's remote for it, as RepoData, and
// the alert's values. The caller sets the profile, the signed-in login, and the session
// (WithWorktree).
func AlertData(name repo.Name, defaultBranch, remote string, alert Alert) Data {
	return RepoData(name, defaultBranch, remote).WithAlert(alert)
}

// WithAlert sets the alert's values. A value another kind's alert has stays empty.
func (d Data) WithAlert(a Alert) Data {
	d.Advisory, d.CVE, d.Severity, d.Package, d.Ecosystem = a.Advisory, a.CVE, a.Severity, a.Package, a.Ecosystem
	d.VulnerableRange, d.PatchedVersion, d.ManifestPath, d.Requires = a.VulnerableRange, a.PatchedVersion,
		a.ManifestPath, a.Requires
	d.Rule, d.Tool, d.Location, d.Message = a.Rule, a.Tool, a.Location, a.Message
	d.SecretType, d.Provider, d.AlertURL, d.NoAlert = a.SecretType, a.Provider, a.URL, a.NoAlert

	return d
}

// SampleAlert returns made-up data for a fix of an alert of kind, used to check a prompt for
// security alerts and to preview it when no alert is open: the sample repository's fields,
// as SampleRepo, a made-up alert's of that kind, and, for a kind a batch takes, a made-up
// batch's checklist (FixUnits), which only a batch prompt reads. The session starts in the
// clone.
func SampleAlert(kind AlertKind) Data {
	d := SampleRepo().WithAlert(sampleAlert(kind))
	if kind != AlertSecretScanning {
		d.FixUnits = sampleFixUnits()
	}

	return d
}

// sampleFixUnits are a made-up batch's units on the sample repository, worst first: a bump
// of a package in a manifest, and a code scanning rule at places in several files.
func sampleFixUnits() FixUnits {
	return FixUnits{
		{
			Kind: AlertDependabot, Severity: "high", Alerts: 6, Package: "lodash", Ecosystem: "npm",
			Manifest: "web/package.json", To: "4.17.21",
		},
		{
			Kind: AlertCodeScanning, Severity: "high", Alerts: 14, Rule: "go/sql-injection", Tool: "CodeQL", Places: 14,
			Files: []string{
				"cmd/migrate/main.go", "internal/admin/users.go", "internal/api/export.go", "internal/api/search.go",
				"internal/store/query.go", "internal/store/report.go",
			},
		},
		{
			Kind: AlertDependabot, Severity: "medium", Alerts: 3, Clones: 1, Package: "golang.org/x/net", Ecosystem: "Go",
			Manifest: "go.mod", To: "0.33.0",
		},
	}
}

// sampleAlert returns a made-up alert of kind on the sample repository.
func sampleAlert(kind AlertKind) Alert {
	const pages = "https://github.com/acme-org/example-repo/security/"

	switch kind {
	case AlertCodeScanning:
		return Alert{
			Kind: kind, URL: pages + "code-scanning/4", Severity: "high", Rule: "go/clear-text-logging", Tool: "CodeQL",
			Message:  "Sensitive data returned by an access to Password flows to a logging call.",
			Location: "internal/auth/login.go:42",
		}
	case AlertSecretScanning:
		return Alert{
			Kind: kind, URL: pages + "secret-scanning/2", Severity: "critical", Location: "config/dev.env:3",
			SecretType: "GitHub Personal Access Token", Provider: "GitHub",
		}
	case AlertDependabot:
		return sampleDependabot()
	default:
		return sampleDependabot()
	}
}

// sampleDependabot returns a made-up Dependabot alert on the sample repository.
func sampleDependabot() Alert {
	return Alert{
		Kind: AlertDependabot, URL: "https://github.com/acme-org/example-repo/security/dependabot/7", Severity: "high",
		Advisory: "GHSA-2c6m-9xrv-q8fj", CVE: "CVE-2026-12345", Package: "golang.org/x/net", Ecosystem: "Go",
		VulnerableRange: "< 0.31.0", PatchedVersion: "0.31.0", ManifestPath: "go.mod", Requires: "0.30.0",
	}
}

// sampleAlertVariants returns the sample alert of kind in the clone and in its own worktree,
// both as is and with its optional text empty: no default branch known, no remote, none of
// the alert's values a kind's alert may lack, and no batch's units, as in a preview.
func sampleAlertVariants(kind AlertKind) []Data {
	full := SampleAlert(kind)
	bare := full
	bare.DefaultBranch, bare.Remote = "", ""
	bare.CVE, bare.PatchedVersion, bare.Requires, bare.ManifestPath = "", "", "", ""
	bare.Location, bare.Message, bare.Provider, bare.Severity = "", "", "", ""
	bare.FixUnits = nil

	out := make([]Data, 0, 4)

	for _, base := range []Data{full, bare} {
		out = append(out, base.WithWorktree(""), base.WithWorktree(sampleAlertWorktree(kind)))
	}

	return out
}

// alertTexts are d's alert values, each sanitized as one line and cut to its limit.
func alertTexts(d *Data) []*string {
	return []*string{
		&d.Advisory, &d.CVE, &d.Severity, &d.Package, &d.Ecosystem, &d.VulnerableRange, &d.PatchedVersion,
		&d.ManifestPath, &d.Requires, &d.Rule, &d.Tool, &d.Location, &d.SecretType, &d.Provider, &d.AlertURL,
	}
}

// sanitizeAlert makes each of d's alert values one plain line within its limit.
func sanitizeAlert(d *Data) {
	for _, field := range alertTexts(d) {
		*field = textutil.Clip(sanitizeLine(*field), maxAlertTextRunes)
	}

	d.Message = textutil.Clip(sanitizeLine(d.Message), maxAlertMessageRunes)
}
