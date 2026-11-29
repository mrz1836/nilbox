package secalerts

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
)

// alertRow is one alert a read listed open, as the sweep stores it.
type alertRow struct {
	number    int
	severity  Severity
	group     string
	fields    fields
	pull      *Pull
	depError  *DependabotError
	url       string
	createdAt *time.Time
	updatedAt *time.Time
}

// fields is what security_alerts.fields holds of an alert: what its card and its row show,
// by kind, each left out where it is empty. It has no field for a secret.
type fields struct {
	// A Dependabot alert's advisory, package, versions, and manifest.
	Summary         string   `json:"summary,omitempty"`
	CVEs            []string `json:"cves,omitempty"`
	AdvisoryURL     string   `json:"advisoryUrl,omitempty"`
	Package         string   `json:"package,omitempty"`
	Ecosystem       string   `json:"ecosystem,omitempty"`
	VulnerableRange string   `json:"vulnerableRange,omitempty"`
	PatchedVersion  string   `json:"patchedVersion,omitempty"`
	ManifestPath    string   `json:"manifestPath,omitempty"`
	Requirements    string   `json:"requirements,omitempty"`
	Scope           Scope    `json:"scope,omitempty"`

	// A code scanning alert's tool and rule, its branch, and what the tool said.
	Tool             string `json:"tool,omitempty"`
	RuleID           string `json:"ruleId,omitempty"`
	RuleName         string `json:"ruleName,omitempty"`
	RuleDescription  string `json:"ruleDescription,omitempty"`
	RuleSeverity     string `json:"ruleSeverity,omitempty"`
	SecuritySeverity string `json:"securitySeverity,omitempty"`
	Ref              string `json:"ref,omitempty"`
	Message          string `json:"message,omitempty"`

	// Where a code scanning alert's newest instance is, or where GitHub first found a
	// secret.
	Location *Location `json:"location,omitempty"`

	// A secret scanning alert's type, whether it was found elsewhere too, whether its
	// provider says it still works, and how far it leaked.
	SecretType             string   `json:"secretType,omitempty"`
	SecretTypeName         string   `json:"secretTypeName,omitempty"`
	MoreLocations          bool     `json:"moreLocations,omitempty"`
	Validity               Validity `json:"validity,omitempty"`
	PubliclyLeaked         bool     `json:"publiclyLeaked,omitempty"`
	MultiRepo              bool     `json:"multiRepo,omitempty"`
	PushProtectionBypassed bool     `json:"pushProtectionBypassed,omitempty"`
}

// dependabotRow converts one of GitHub's Dependabot alerts: grouped by its advisory's GHSA
// ID, its severity mapped from GraphQL's (MODERATE is medium).
func dependabotRow(a github.DependabotAlert) alertRow {
	row := alertRow{
		number: a.Number, severity: dependabotSeverity(a.Severity), group: a.GHSA, url: a.URL,
		createdAt: timeOrNil(a.CreatedAt),
		fields: fields{
			Summary: a.Summary, CVEs: a.CVEs, AdvisoryURL: a.AdvisoryURL, Package: a.Package, Ecosystem: a.Ecosystem,
			VulnerableRange: a.VulnerableRange, PatchedVersion: a.PatchedVersion, ManifestPath: a.ManifestPath,
			Requirements: a.Requirements, Scope: dependencyScope(a.Scope),
		},
	}

	if p := a.DependabotPull; p != nil {
		row.pull = alertPull(*p)
	}

	if e := a.DependabotError; e != nil {
		row.depError = &DependabotError{Type: e.Type, Title: e.Title}
	}

	return row
}

// codeScanningRow converts one of GitHub's code scanning alerts: grouped by its tool and
// rule, its severity its security severity, or, for a rule that gives none, the rule's own.
func codeScanningRow(a github.CodeScanningAlert) alertRow {
	rule := a.RuleID
	if rule == "" {
		rule = a.RuleName
	}

	if rule == "" {
		rule = "#" + strconv.Itoa(a.Number) // a rule without a name is a group of its own
	}

	loc := location(a.Location)

	return alertRow{
		number: a.Number, severity: codeScanningSeverity(a.SecuritySeverity, a.RuleSeverity), group: a.Tool + "/" + rule,
		url: a.URL, createdAt: timeOrNil(a.CreatedAt), updatedAt: timeOrNil(a.UpdatedAt),
		fields: fields{
			Tool: a.Tool, RuleID: a.RuleID, RuleName: a.RuleName, RuleDescription: a.RuleDescription,
			RuleSeverity: a.RuleSeverity, SecuritySeverity: a.SecuritySeverity, Ref: a.Ref, Message: a.Message,
			Location: loc,
		},
	}
}

// secretScanningRow converts one of GitHub's secret scanning alerts, which has no field
// for the secret: grouped by its type, though its card is the alert itself, and critical,
// since GitHub gives a secret no severity and a leaked one comes first.
func secretScanningRow(a github.SecretScanningAlert) alertRow {
	typ := a.SecretType
	if typ == "" {
		typ = "secret"
	}

	return alertRow{
		number: a.Number, severity: SeverityCritical, group: typ, url: a.URL,
		createdAt: timeOrNil(a.CreatedAt), updatedAt: timeOrNil(a.UpdatedAt),
		fields: fields{
			SecretType: a.SecretType, SecretTypeName: a.SecretTypeName, Location: location(a.Location),
			MoreLocations: a.MoreLocations, Validity: validity(a.Validity), PubliclyLeaked: a.PubliclyLeaked,
			MultiRepo: a.MultiRepo, PushProtectionBypassed: a.PushProtectionBypassed,
		},
	}
}

// dependabotSeverity maps GraphQL's severity of an advisory: CRITICAL, HIGH, MODERATE (or
// MEDIUM), and LOW. Anything else is medium, so an alert is never left out for a word this
// build doesn't know.
func dependabotSeverity(s string) Severity {
	switch strings.ToUpper(s) {
	case "CRITICAL":
		return SeverityCritical
	case "HIGH":
		return SeverityHigh
	case "LOW":
		return SeverityLow
	default:
		return SeverityMedium
	}
}

// codeScanningSeverity maps a code scanning rule's security severity (critical, high,
// medium, or low), or, when it gives none, the rule's own severity: error is high, warning
// medium, and note or none low. Anything else is medium.
func codeScanningSeverity(security, rule string) Severity {
	if s := Severity(strings.ToLower(security)); s.rank() < len(Severities()) {
		return s
	}

	switch strings.ToLower(rule) {
	case "error":
		return SeverityHigh
	case "note", "none":
		return SeverityLow
	default:
		return SeverityMedium
	}
}

// dependencyScope maps GraphQL's dependency scope: RUNTIME or DEVELOPMENT, else unknown.
func dependencyScope(s string) Scope {
	switch strings.ToUpper(s) {
	case "RUNTIME":
		return ScopeRuntime
	case "DEVELOPMENT":
		return ScopeDevelopment
	default:
		return ScopeUnknown
	}
}

// validity maps a secret's validity: active or inactive, else unknown.
func validity(s string) Validity {
	if v := Validity(strings.ToLower(s)); v == ValidityActive || v == ValidityInactive {
		return v
	}

	return ValidityUnknown
}

// alertPull converts a pull request an alert's read names.
func alertPull(p github.AlertPull) *Pull {
	return &Pull{
		Number: p.Number, State: pullState(p.State), MergedAt: formatTime(timeOrNil(p.MergedAt)), HeadRef: p.HeadRef,
		Checks: p.Checks,
	}
}

// pullState maps GitHub's state of a pull request: OPEN, CLOSED, or MERGED; anything else
// reads as open.
func pullState(s string) PullState {
	switch s {
	case github.StateMerged:
		return PullMerged
	case github.StateClosed:
		return PullClosed
	default:
		return PullOpen
	}
}

// location converts where an alert points, nil for nowhere in a file.
func location(l github.AlertLocation) *Location {
	if l == (github.AlertLocation{}) {
		return nil
	}

	return &Location{Path: l.Path, StartLine: l.StartLine, EndLine: l.EndLine, Commit: l.Commit}
}

// isGeneric reports whether a secret's type is one GitHub's default list leaves out, which
// only the generic secrets' read lists.
func isGeneric(secretType string) bool {
	return slices.Contains(github.GenericSecretTypes(), secretType)
}

// timeOrNil is t, or nil for the zero time GitHub's null decodes to.
func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}

	u := t.UTC()

	return &u
}

// RequirementWords is what a manifest requires, as a Dependabot alert's
// vulnerableRequirements says it, as people read it: an exact version without GitHub's
// "=" ("= v0.3.7" reads "v0.3.7"), and anything else, a range or a constraint, as GitHub
// writes it (">= 1.0.0, < 1.2.3", "^4.1.0"). The window words it the same way
// (requirementWords in lib/security.ts).
func RequirementWords(requirements string) string {
	words := strings.TrimSpace(requirements)

	version, exact := strings.CutPrefix(words, "=")
	if !exact {
		return words
	}

	version = strings.TrimSpace(version)
	if version == "" || strings.ContainsAny(version, " ,<>=!~^|") {
		return words
	}

	return version
}
