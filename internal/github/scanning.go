package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/repo"
)

// The scanning reads list one repository's open code scanning or secret scanning alerts
// with one REST GET each, as many as GitHub lists on a page (scanningPerPage). They never
// ask for a second page: GitHub's Link naming one says the list was cut (AlertList's
// Truncated). Each GET is sent with the ETag its last answer carried, so while nothing
// changed GitHub answers 304 Not Modified, which costs nothing.
const (
	scanningPerPage = 100

	codeScanningKind   = "code-scanning"
	secretScanningKind = "secret-scanning"
)

var (
	// ErrAlertsDisabled is returned when GitHub answers a scanning read 403 or 404 in words
	// that say the feature is off for the repository, as "Code scanning is not enabled for
	// this repository", "no analysis found", or "Secret scanning is disabled on this
	// repository": no alert of that kind can be open there. It wraps GitHub's answer.
	ErrAlertsDisabled = errors.New("the alerts are off for the repository")

	// ErrAlertsRefused is returned when GitHub answers a scanning read 403 or 404 for any
	// other reason than its rate limits or the token itself: an account without access to
	// the alerts, which GitHub may answer 404 to hide them, as it hides a repository; an
	// organization's SAML single sign-on the token wasn't authorized for; or a scope the
	// token lacks, which a *ScopeError in its chain names (ErrScopeRefused). What is open
	// there is unknown, never none. The sweep asks only about repositories it knows, so a
	// 404 is never read as one gone. It wraps GitHub's answer.
	ErrAlertsRefused = errors.New("GitHub refused to show the repository's alerts")
)

// GenericSecretTypes are the secret types GitHub's default secret scanning list leaves out,
// which a read lists only when it names them (SecretScanningAlerts' types): passwords,
// generic API keys, and high-entropy strings, in the order a read names them.
func GenericSecretTypes() []string {
	return []string{"password", "generic_api_key", "generic_high_entropy_secret"}
}

// featureOffWords are the words, in lower case, GitHub's 403 or 404 to a scanning read
// says a feature is off with: "Code scanning is not enabled", "Secret scanning is
// disabled", "Advanced Security must be enabled" (and Code Security's and Secret
// Protection's, as the features are named since), and "no analysis found", for code
// scanning that never uploaded an analysis.
func featureOffWords() []string {
	return []string{"not enabled", "is disabled", "must be enabled", "no analysis found"}
}

// AlertList is one repository's open alerts of one kind, as a scanning read lists them.
type AlertList[T any] struct {
	// Alerts are the open alerts, at most 100, newest first, as GitHub lists them. Never
	// nil.
	Alerts []T

	// ETag is the answer's ETag, which the next read of the same list sends back, "" when
	// GitHub sent none.
	ETag string

	// Truncated reports GitHub listing more than Alerts holds (its Link names a next
	// page), which the read never asks for: the rest are on GitHub alone.
	Truncated bool
}

// AlertLocation is where in a repository an alert points: a file's path and its lines,
// and the commit, "" for a location that isn't in a file, as a secret in an issue's text.
type AlertLocation struct {
	Path      string
	StartLine int
	EndLine   int
	Commit    string
}

// CodeScanningAlert is one open code scanning alert, as GitHub's REST API lists it.
type CodeScanningAlert struct {
	// Number is the alert's number in its repository, State its state (open), and URL its
	// page on GitHub.
	Number int
	State  string
	URL    string

	// CreatedAt is when GitHub raised it, and UpdatedAt when it last changed, zero when
	// GitHub doesn't say.
	CreatedAt time.Time
	UpdatedAt time.Time

	// RuleID and RuleName name the rule, as go/clear-text-logging, RuleDescription says it
	// in a line, RuleSeverity is the rule's own (none, note, warning, or error), and
	// SecuritySeverity its security severity (critical, high, medium, or low), "" for a
	// rule that gives none.
	RuleID           string
	RuleName         string
	RuleDescription  string
	RuleSeverity     string
	SecuritySeverity string

	// Tool is the tool that found it, as CodeQL.
	Tool string

	// Ref is the branch or ref of its most recent instance, as refs/heads/main, Location
	// where that instance is, and Message what the tool said of it.
	Ref      string
	Location AlertLocation
	Message  string
}

// SecretScanningAlert is one open secret scanning alert, as GitHub's REST API lists it.
// It has no field for the secret: the read asks GitHub to leave it out (hide_secret), and
// a secret GitHub sends anyway is never decoded, so the app never holds one.
type SecretScanningAlert struct {
	// Number is the alert's number in its repository, State its state (open), and URL its
	// page on GitHub.
	Number int
	State  string
	URL    string

	// CreatedAt is when GitHub raised it, and UpdatedAt when it last changed.
	CreatedAt time.Time
	UpdatedAt time.Time

	// SecretType is the kind of secret, as github_personal_access_token, and
	// SecretTypeName its name for people (GitHub Personal Access Token).
	SecretType     string
	SecretTypeName string

	// Location is where GitHub first found it (first_location_detected), and
	// MoreLocations reports it found in other places too.
	Location      AlertLocation
	MoreLocations bool

	// Validity is whether the secret's provider says it still works: active, inactive,
	// or unknown.
	Validity string

	// PubliclyLeaked reports it found in public too, MultiRepo in other repositories, and
	// PushProtectionBypassed someone pushing it past push protection.
	PubliclyLeaked         bool
	MultiRepo              bool
	PushProtectionBypassed bool

	// Resolution is how it was resolved, "" while it is open.
	Resolution string
}

// CodeScanningAlerts reads repository r's open code scanning alerts on its default branch,
// at most 100, with one REST GET (one point on a 200, counted for
// PurposeSecurityCodeScanning), sent with etag, the ETag the last answer carried (""
// for none). While nothing changed GitHub answers 304, which costs nothing and returns
// ErrNotModified: the last answer still holds. A repository with code scanning off is
// ErrAlertsDisabled, and one GitHub refuses or hides the alerts of, a 404 included,
// ErrAlertsRefused, with a *ScopeError in its chain when the token lacks a scope GitHub
// takes the read with.
func (c *Client) CodeScanningAlerts(
	ctx context.Context, tok Token, r repo.Name, etag string,
) (*AlertList[CodeScanningAlert], error) {
	list, err := listAlerts(WithPurpose(ctx, PurposeSecurityCodeScanning), c, tok, r, codeScanningKind,
		scanningQuery(nil), etag, restCodeScanningAlert.alert)

	return list, Redact(err, tok)
}

// SecretScanningAlerts reads repository r's open secret scanning alerts, at most 100, as
// CodeScanningAlerts reads code scanning's (counted for PurposeSecuritySecrets), always
// asking GitHub to leave each secret out (hide_secret=true): without it, the answer holds
// the secret itself. A secret GitHub sends anyway is never decoded.
//
// With no types, it lists GitHub's default list, which leaves out the generic types
// (GenericSecretTypes). With types, it lists those types alone, named in one read as
// secret_type=password,generic_api_key,... with its own ETag. Should GitHub refuse that
// list for any reason but a 404, the feature being off, a scope, its rate limits, or the
// token, it reads each type on its own, in turn, and merges what they list by alert
// number, newest first: an answer that carries no ETag, so the next read of the types is
// never conditional, and that fails as soon as one of them does.
func (c *Client) SecretScanningAlerts(
	ctx context.Context, tok Token, r repo.Name, etag string, types ...string,
) (*AlertList[SecretScanningAlert], error) {
	ctx = WithPurpose(ctx, PurposeSecuritySecrets)

	list, err := c.secretAlerts(ctx, tok, r, etag, types)
	if len(types) > 1 && joinedTypesRefused(err) {
		list, err = c.secretAlertsByType(ctx, tok, r, types)
	}

	return list, Redact(err, tok)
}

// secretAlerts sends one secret scanning read of r, of types or of GitHub's default list
// for none, with etag.
func (c *Client) secretAlerts(
	ctx context.Context, tok Token, r repo.Name, etag string, types []string,
) (*AlertList[SecretScanningAlert], error) {
	return listAlerts(ctx, c, tok, r, secretScanningKind, secretScanningQuery(types), etag, restSecretScanningAlert.alert)
}

// secretAlertsByType reads each of types' open alerts on r on its own, in turn, and merges
// them (mergeSecretLists). The first read that fails fails it.
func (c *Client) secretAlertsByType(
	ctx context.Context, tok Token, r repo.Name, types []string,
) (*AlertList[SecretScanningAlert], error) {
	lists := make([]*AlertList[SecretScanningAlert], 0, len(types))

	for _, typ := range types {
		list, err := c.secretAlerts(ctx, tok, r, "", []string{typ})
		if err != nil {
			return nil, err
		}

		lists = append(lists, list)
	}

	return mergeSecretLists(lists), nil
}

// mergeSecretLists merges lists by alert number, newest first, as GitHub orders a list:
// each alert once, the merge cut short when any list was, and with no ETag, since no one
// read answered it.
func mergeSecretLists(lists []*AlertList[SecretScanningAlert]) *AlertList[SecretScanningAlert] {
	out := &AlertList[SecretScanningAlert]{Alerts: []SecretScanningAlert{}}
	seen := map[int]bool{}

	for _, list := range lists {
		out.Truncated = out.Truncated || list.Truncated

		for _, alert := range list.Alerts {
			if !seen[alert.Number] {
				seen[alert.Number] = true
				out.Alerts = append(out.Alerts, alert)
			}
		}
	}

	slices.SortStableFunc(out.Alerts, func(a, b SecretScanningAlert) int {
		if newer := b.CreatedAt.Compare(a.CreatedAt); newer != 0 {
			return newer
		}

		return b.Number - a.Number
	})

	return out
}

// joinedTypesRefused reports whether err is GitHub refusing a read that named several
// secret types at once, which a read of each type on its own may get past: a 4xx answer
// but a 404, which hides the alerts whatever the types, one saying the feature is off, one
// for want of a scope, a rate limit, and the token refused.
func joinedTypesRefused(err error) bool {
	status, ok := errors.AsType[*StatusError](err)
	if !ok || errors.Is(err, ErrAlertsDisabled) || errors.Is(err, ErrScopeRefused) || IsBadCredentials(err) ||
		RateLimited(err) {
		return false
	}

	return status.StatusCode >= http.StatusBadRequest && status.StatusCode < http.StatusInternalServerError &&
		status.StatusCode != http.StatusNotFound
}

// secretScanningQuery is a secret scanning read's query: the open alerts, a full page of
// them, without the secret, and, when it names types, those alone, joined with commas as
// GitHub reads its list.
func secretScanningQuery(types []string) string {
	query := scanningQuery(url.Values{"hide_secret": {"true"}})
	if len(types) == 0 {
		return query
	}

	escaped := make([]string, 0, len(types))
	for _, typ := range types {
		escaped = append(escaped, url.QueryEscape(typ))
	}

	return query + "&secret_type=" + strings.Join(escaped, ",")
}

// scanningQuery is a scanning read's query: the open alerts, a full page of them, and
// extra.
func scanningQuery(extra url.Values) string {
	query := url.Values{"state": {"open"}, "per_page": {strconv.Itoa(scanningPerPage)}}
	maps.Copy(query, extra)

	return query.Encode()
}

// listAlerts sends one scanning read of kind's alerts on r, with query and etag, and
// converts each alert GitHub lists with convert, which drops one it returns false for.
func listAlerts[W, T any](
	ctx context.Context, c *Client, tok Token, r repo.Name, kind, query, etag string, convert func(W) (T, bool),
) (*AlertList[T], error) {
	what := strings.ReplaceAll(kind, "-", " ")

	if !r.Valid() {
		return nil, fmt.Errorf("read the %s alerts: %w: %q", what, repo.ErrInvalid, r.String())
	}

	path := "/repos/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Repo) + "/" + kind + "/alerts?" + query

	raw, header, err := c.do(ctx, tok, http.MethodGet, path, nil, withETag(etag))
	if err != nil {
		return nil, fmt.Errorf("read the %s alerts of %s: %w", what, r, scanningError(err))
	}

	var listed []W
	if err = json.Unmarshal(raw, &listed); err != nil {
		return nil, fmt.Errorf("%w: decode the %s alerts of %s: %w", ErrMalformedResponse, what, r, err)
	}

	if listed == nil {
		return nil, fmt.Errorf("%w: decode the %s alerts of %s: %w", ErrMalformedResponse, what, r, errNullList)
	}

	out := &AlertList[T]{
		Alerts: make([]T, 0, len(listed)), ETag: header.Get("ETag"), Truncated: nextPageLink.MatchString(header.Get("Link")),
	}

	for _, w := range listed {
		if alert, ok := convert(w); ok {
			out.Alerts = append(out.Alerts, alert)
		}
	}

	return out, nil
}

// scanningError names what a refused scanning read's err says: the feature off
// (ErrAlertsDisabled), or the alerts refused or hidden (ErrAlertsRefused), for want of a
// scope (a *ScopeError, wrapping err) or any other reason, each wrapping err. A 304, a
// rate limit, a token GitHub refused, and any other answer are err as it is.
func scanningError(err error) error {
	status, ok := errors.AsType[*StatusError](err)
	if !ok || IsBadCredentials(err) || RateLimited(err) {
		return err
	}

	if status.StatusCode != http.StatusForbidden && status.StatusCode != http.StatusNotFound {
		return err
	}

	if featureOff(status.Message) {
		return fmt.Errorf("%w: %w", ErrAlertsDisabled, err)
	}

	if accepted, missing := status.MissingScope(); missing {
		return fmt.Errorf("%w: %w", ErrAlertsRefused, &ScopeError{Accepted: accepted, Err: err})
	}

	return fmt.Errorf("%w: %w", ErrAlertsRefused, err)
}

// featureOff reports whether message, GitHub's words in a refusal, says a feature is off
// (featureOffWords).
func featureOff(message string) bool {
	lower := strings.ToLower(message)

	for _, words := range featureOffWords() {
		if strings.Contains(lower, words) {
			return true
		}
	}

	return false
}

// restAlertLocation is a location as the scanning reads list it. A secret's location that
// isn't in a file has none of its fields but its own URL, which isn't read.
type restAlertLocation struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	CommitSHA string `json:"commit_sha"`
}

// location converts the location, its commit given as commit when the location carries
// none of its own.
func (l *restAlertLocation) location(commit string) AlertLocation {
	if l == nil {
		return AlertLocation{Commit: commit}
	}

	if l.CommitSHA != "" {
		commit = l.CommitSHA
	}

	return AlertLocation{Path: l.Path, StartLine: l.StartLine, EndLine: l.EndLine, Commit: commit}
}

// restCodeScanningAlert is one code scanning alert as the REST API lists it. GitHub's nulls
// decode to zero values.
type restCodeScanningAlert struct {
	Number    int       `json:"number"`
	State     string    `json:"state"`
	HTMLURL   string    `json:"html_url"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Rule      struct {
		ID                    string `json:"id"`
		Name                  string `json:"name"`
		Description           string `json:"description"`
		Severity              string `json:"severity"`
		SecuritySeverityLevel string `json:"security_severity_level"`
	} `json:"rule"`
	Tool struct {
		Name string `json:"name"`
	} `json:"tool"`
	MostRecentInstance *struct {
		Ref       string `json:"ref"`
		CommitSHA string `json:"commit_sha"`
		Message   struct {
			Text string `json:"text"`
		} `json:"message"`
		Location *restAlertLocation `json:"location"`
	} `json:"most_recent_instance"`
}

// alert converts the alert; ok is false for one without a number.
func (a restCodeScanningAlert) alert() (CodeScanningAlert, bool) {
	if a.Number <= 0 {
		return CodeScanningAlert{}, false
	}

	out := CodeScanningAlert{
		Number: a.Number, State: a.State, URL: a.HTMLURL, CreatedAt: a.CreatedAt.UTC(), UpdatedAt: a.UpdatedAt.UTC(),
		RuleID: a.Rule.ID, RuleName: a.Rule.Name, RuleDescription: a.Rule.Description,
		RuleSeverity: a.Rule.Severity, SecuritySeverity: a.Rule.SecuritySeverityLevel, Tool: a.Tool.Name,
	}

	if inst := a.MostRecentInstance; inst != nil {
		out.Ref, out.Message, out.Location = inst.Ref, inst.Message.Text, inst.Location.location(inst.CommitSHA)
	}

	return out, true
}

// restSecretScanningAlert is one secret scanning alert as the REST API lists it, without
// the secret: it has no field for it, so a secret GitHub sends is never decoded. GitHub's
// nulls decode to zero values.
type restSecretScanningAlert struct {
	Number                 int                `json:"number"`
	State                  string             `json:"state"`
	HTMLURL                string             `json:"html_url"`
	CreatedAt              time.Time          `json:"created_at"`
	UpdatedAt              time.Time          `json:"updated_at"`
	SecretType             string             `json:"secret_type"`
	SecretTypeDisplayName  string             `json:"secret_type_display_name"`
	FirstLocationDetected  *restAlertLocation `json:"first_location_detected"`
	HasMoreLocations       bool               `json:"has_more_locations"`
	Validity               string             `json:"validity"`
	PubliclyLeaked         bool               `json:"publicly_leaked"`
	MultiRepo              bool               `json:"multi_repo"`
	PushProtectionBypassed bool               `json:"push_protection_bypassed"`
	Resolution             string             `json:"resolution"`
}

// alert converts the alert; ok is false for one without a number.
func (a restSecretScanningAlert) alert() (SecretScanningAlert, bool) {
	if a.Number <= 0 {
		return SecretScanningAlert{}, false
	}

	return SecretScanningAlert{
		Number: a.Number, State: a.State, URL: a.HTMLURL, CreatedAt: a.CreatedAt.UTC(), UpdatedAt: a.UpdatedAt.UTC(),
		SecretType: a.SecretType, SecretTypeName: a.SecretTypeDisplayName,
		Location: a.FirstLocationDetected.location(""), MoreLocations: a.HasMoreLocations,
		Validity: a.Validity, PubliclyLeaked: a.PubliclyLeaked, MultiRepo: a.MultiRepo,
		PushProtectionBypassed: a.PushProtectionBypassed, Resolution: a.Resolution,
	}, true
}
