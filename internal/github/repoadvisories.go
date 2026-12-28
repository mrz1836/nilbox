package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A repository's own security advisory, where a vulnerability reported in it is fixed and
// then published, is kept at .../security-advisories/{ghsa} of the REST API alone, on the
// repository the advisory is for, never on its temporary private fork. GitHub shows one that
// isn't published only to the repository's admins and security managers and to the people
// the advisory names, and answers anyone else 404. Its API reads one, comments on it, and
// changes it, and has no way to merge its fork's pull requests, nor to delete the fork.
// GitHub's own database of published advisories is read elsewhere (AdvisoryRanges).

// The states of a repository's security advisory, as GitHub names them.
const (
	// AdvisoryTriage is a report someone sent privately, which nobody accepted yet.
	AdvisoryTriage = "triage"

	// AdvisoryDraft is one being worked on: a report accepted, or one a maintainer opened.
	AdvisoryDraft = "draft"

	// AdvisoryPublished is public, and AdvisoryClosed and AdvisoryWithdrawn are over.
	AdvisoryPublished = "published"
	AdvisoryClosed    = "closed"
	AdvisoryWithdrawn = "withdrawn"
)

// ErrAdvisoryHidden is returned for an advisory GitHub doesn't show the account, or won't
// let it change: there is none, or the account is neither an admin or a security manager of
// the repository nor named by the advisory.
var ErrAdvisoryHidden = errors.New("GitHub doesn't show the security advisory to this account")

// ghsaPattern is a GHSA ID as GitHub writes one.
var ghsaPattern = regexp.MustCompile(`^GHSA(?:-[23456789cfghjmpqrvwx]{4}){3}$`)

// AdvisoryRef names a security advisory of a repository, the public one it is for.
type AdvisoryRef struct {
	Repo repo.Name
	GHSA string
}

// String writes it as "GHSA-2c3f-4g5h-6j7m of acme-org/example-repo".
func (r AdvisoryRef) String() string {
	return r.GHSA + " of " + r.Repo.String()
}

// path is the advisory's REST path, or ErrInvalidWrite for a name or an ID GitHub never
// gives, so nothing else reaches a path.
func (r AdvisoryRef) path() (string, error) {
	if !r.Repo.Valid() || !ghsaPattern.MatchString(r.GHSA) {
		return "", fmt.Errorf("%w: the security advisory %q", ErrInvalidWrite, r.String())
	}

	return "/repos/" + url.PathEscape(r.Repo.Owner) + "/" + url.PathEscape(r.Repo.Repo) + "/security-advisories/" + r.GHSA, nil
}

// RepoAdvisory is a repository's security advisory as GitHub holds it.
type RepoAdvisory struct {
	GHSA string

	// CVE is its CVE ID, or "" while it has none.
	CVE string

	// Summary is its title, and Description its text, as markdown.
	Summary     string
	Description string

	// Severity is critical, high, medium, or low, or "" while nobody rated it.
	Severity string

	// State is one of the Advisory constants.
	State string

	// URL is its page on GitHub.
	URL string

	// Fork is its temporary private fork, or the zero Name with none.
	Fork repo.Name

	// Packages are the packages it affects, each with the versions. Never nil.
	Packages []AdvisoryPackage

	UpdatedAt time.Time

	// PublishedAt is when it was published, or zero.
	PublishedAt time.Time

	// ETag is the answer's, for the next read to ask whether anything changed.
	ETag string
}

// AdvisoryPackage is one package an advisory affects.
type AdvisoryPackage struct {
	// Ecosystem and Name are the package's, as in "go" and "example.com/acme/widget".
	Ecosystem string
	Name      string

	// Range is the versions it affects, as in "< 1.4.2", and Patched the first with the fix;
	// each "" while the advisory doesn't say.
	Range   string
	Patched string

	// Functions are the vulnerable functions it names. Never nil.
	Functions []string
}

// AdvisoryComment is one comment on an advisory that isn't published.
type AdvisoryComment struct {
	ID        int64
	Author    string
	Body      string
	URL       string
	CreatedAt time.Time
}

// AdvisoryComments are an advisory's comments, and the answer's ETag for the next read.
type AdvisoryComments struct {
	// Comments is never nil.
	Comments []AdvisoryComment
	ETag     string
}

// ForkPulls are the pull requests of an advisory's private fork, and the answer's ETag for
// the next read.
type ForkPulls struct {
	// Pulls is never nil.
	Pulls []ForkPull
	ETag  string
}

// ForkPull is a pull request on an advisory's temporary private fork.
type ForkPull struct {
	Number int
	Title  string
	URL    string

	// Head is its newest commit.
	Head string

	// Open reports one still open, and MergedAt when one merged, or zero.
	Open     bool
	Draft    bool
	MergedAt time.Time
}

// restAdvisory is an advisory as the REST API answers it, as much as RepoAdvisory keeps.
type restAdvisory struct {
	GHSA        string     `json:"ghsa_id"`
	CVE         string     `json:"cve_id"`
	Summary     string     `json:"summary"`
	Description string     `json:"description"`
	Severity    string     `json:"severity"`
	State       string     `json:"state"`
	HTMLURL     string     `json:"html_url"`
	UpdatedAt   time.Time  `json:"updated_at"`
	PublishedAt *time.Time `json:"published_at"`
	PrivateFork *struct {
		FullName string `json:"full_name"`
	} `json:"private_fork"`
	Vulnerabilities []restAdvisoryPackage `json:"vulnerabilities"`
}

// restAdvisoryPackage is one affected package as the REST API answers it, and takes it.
type restAdvisoryPackage struct {
	Package   restPackage `json:"package"`
	Range     string      `json:"vulnerable_version_range"`
	Patched   string      `json:"patched_versions"`
	Functions []string    `json:"vulnerable_functions"`
}

// restPackage names a package.
type restPackage struct {
	Ecosystem string `json:"ecosystem"`
	Name      string `json:"name"`
}

// advisory converts it.
func (a *restAdvisory) advisory(etag string) *RepoAdvisory {
	out := &RepoAdvisory{
		GHSA: a.GHSA, CVE: a.CVE, Summary: a.Summary, Description: a.Description, Severity: a.Severity, State: a.State,
		URL:      a.HTMLURL,
		Packages: make([]AdvisoryPackage, 0, len(a.Vulnerabilities)), UpdatedAt: a.UpdatedAt.UTC(), ETag: etag,
	}

	if a.PublishedAt != nil {
		out.PublishedAt = a.PublishedAt.UTC()
	}

	if a.PrivateFork != nil {
		// A name that isn't one names no fork, so nothing takes the advisory for its own.
		if fork, err := repo.Parse(a.PrivateFork.FullName); err == nil {
			out.Fork = fork
		}
	}

	for _, v := range a.Vulnerabilities {
		out.Packages = append(out.Packages, AdvisoryPackage{
			Ecosystem: v.Package.Ecosystem, Name: v.Package.Name, Range: v.Range, Patched: v.Patched,
			Functions: append([]string{}, v.Functions...),
		})
	}

	return out
}

// FetchAdvisory reads the security advisory ref, with one REST request. With etag, an
// earlier read's (RepoAdvisory.ETag), an advisory that hasn't changed since is
// ErrNotModified, which costs nothing. One the account can't see is ErrAdvisoryHidden.
func (c *Client) FetchAdvisory(ctx context.Context, tok Token, ref AdvisoryRef, etag string) (*RepoAdvisory, error) {
	got, err := c.fetchAdvisory(ctx, tok, ref, etag)

	return got, Redact(err, tok)
}

// FetchAdvisoryComments reads a page of at most a hundred comments on the security advisory
// ref, with one REST request, which costs nothing, and is ErrNotModified, while none changed
// since the read that gave etag.
func (c *Client) FetchAdvisoryComments(ctx context.Context, tok Token, ref AdvisoryRef, etag string,
) (*AdvisoryComments, error) {
	got, err := c.fetchAdvisoryComments(ctx, tok, ref, etag)

	return got, Redact(err, tok)
}

// FetchForkPulls reads the pull requests of an advisory's temporary private fork, the newest
// hundred, open or not, with one REST request, free like FetchAdvisoryComments' while none
// changed since the read that gave etag. A fork GitHub deleted is ErrAdvisoryHidden.
func (c *Client) FetchForkPulls(ctx context.Context, tok Token, fork repo.Name, etag string) (*ForkPulls, error) {
	got, err := c.fetchForkPulls(ctx, tok, fork, etag)

	return got, Redact(err, tok)
}

// AcceptAdvisory accepts the report ref as a draft advisory, with one REST request through
// the write gate, and returns the advisory as it stands after. One GitHub left in another
// state is ErrEditIgnored.
func (c *Client) AcceptAdvisory(ctx context.Context, tok Token, ref AdvisoryRef) (*RepoAdvisory, error) {
	got, err := c.patchAdvisory(ctx, tok, ref, "accept", map[string]any{"state": AdvisoryDraft})
	if err == nil && got.State != AdvisoryDraft {
		err = uierr.New(fmt.Sprintf("GitHub didn't accept %s: it is still in %s.", ref, nonEmpty(got.State, "another state")),
			fmt.Errorf("accept %s: %w", ref, ErrEditIgnored))
	}

	if err != nil {
		return nil, Redact(err, tok)
	}

	return got, nil
}

// SetAdvisoryPackages replaces the packages the advisory ref affects with packages, with one
// REST request through the write gate, and returns the advisory as it stands after. GitHub
// replaces the whole list, so a caller sends every package of the advisory as it just read
// it, changed or not. An answer whose versions aren't the ones sent is ErrEditIgnored.
func (c *Client) SetAdvisoryPackages(ctx context.Context, tok Token, ref AdvisoryRef, packages []AdvisoryPackage,
) (*RepoAdvisory, error) {
	if len(packages) == 0 {
		return nil, fmt.Errorf("%w: no package for %s", ErrInvalidWrite, ref)
	}

	send := make([]restAdvisoryPackage, 0, len(packages))
	for _, p := range packages {
		send = append(send, restAdvisoryPackage{
			Package: restPackage{Ecosystem: p.Ecosystem, Name: p.Name}, Range: p.Range, Patched: p.Patched,
			Functions: append([]string{}, p.Functions...),
		})
	}

	got, err := c.patchAdvisory(ctx, tok, ref, "change the versions of", map[string]any{"vulnerabilities": send})
	if err == nil && !sameVersions(got.Packages, packages) {
		err = uierr.New(fmt.Sprintf("GitHub didn't take the versions of %s as they were sent. Look at it on GitHub.", ref),
			fmt.Errorf("change the versions of %s: %w", ref, ErrEditIgnored))
	}

	if err != nil {
		return nil, Redact(err, tok)
	}

	return got, nil
}

// sameVersions reports the same packages with the same versions, in order.
func sameVersions(a, b []AdvisoryPackage) bool {
	return slices.EqualFunc(a, b, func(x, y AdvisoryPackage) bool {
		return x.Name == y.Name && x.Range == y.Range && x.Patched == y.Patched
	})
}

// PublishAdvisory makes the draft advisory ref public, with one REST request through the
// write gate, and returns it as it stands after. It can't be undone: GitHub tells everyone who
// depends on its packages, and deletes its private fork. A caller asks the user first, and
// checks on a fresh read that the fix is merged, released, and named (internal/advisories,
// the one caller there is). One GitHub left in another state is ErrEditIgnored.
func (c *Client) PublishAdvisory(ctx context.Context, tok Token, ref AdvisoryRef) (*RepoAdvisory, error) {
	got, err := c.patchAdvisory(ctx, tok, ref, "publish", map[string]any{"state": AdvisoryPublished})
	if err == nil && got.State != AdvisoryPublished {
		err = uierr.New(fmt.Sprintf("GitHub didn't publish %s: it is still in %s.", ref, nonEmpty(got.State, "another state")),
			fmt.Errorf("publish %s: %w", ref, ErrEditIgnored))
	}

	if err != nil {
		return nil, Redact(err, tok)
	}

	return got, nil
}

// AddAdvisoryComment posts body as a comment on the security advisory ref, which the people
// it names see, with one REST request through the write gate.
func (c *Client) AddAdvisoryComment(ctx context.Context, tok Token, ref AdvisoryRef, body string) (*AdvisoryComment, error) {
	got, err := c.addAdvisoryComment(ctx, tok, ref, body)

	return got, Redact(err, tok)
}

// fetchAdvisory sends the read and decodes the answer.
func (c *Client) fetchAdvisory(ctx context.Context, tok Token, ref AdvisoryRef, etag string) (*RepoAdvisory, error) {
	path, err := ref.path()
	if err != nil {
		return nil, err
	}

	raw, header, err := c.do(ctx, tok, http.MethodGet, path, nil, withETag(etag))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", ref, advisoryHidden(err))
	}

	return decodeAdvisory(ref, raw, header.Get("ETag"))
}

// decodeAdvisory decodes raw as the advisory ref; an answer about any other is malformed.
func decodeAdvisory(ref AdvisoryRef, raw []byte, etag string) (*RepoAdvisory, error) {
	var answer restAdvisory
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, fmt.Errorf("%w: decode %s: %w", ErrMalformedResponse, ref, err)
	}

	if !strings.EqualFold(answer.GHSA, ref.GHSA) {
		return nil, fmt.Errorf("%w: the answer about %s is about %q", ErrMalformedResponse, ref, answer.GHSA)
	}

	return answer.advisory(etag), nil
}

// restAdvisoryComment is a comment on an advisory as the REST API answers it.
type restAdvisoryComment struct {
	ID        int64     `json:"id"`
	Body      string    `json:"body"`
	HTMLURL   string    `json:"html_url"`
	CreatedAt time.Time `json:"created_at"`
	User      *struct {
		Login string `json:"login"`
	} `json:"user"`
}

// comment converts it.
func (a *restAdvisoryComment) comment() AdvisoryComment {
	out := AdvisoryComment{ID: a.ID, Body: a.Body, URL: a.HTMLURL, CreatedAt: a.CreatedAt.UTC()}
	if a.User != nil {
		out.Author = a.User.Login
	}

	return out
}

// advisoryCommentsMax is how many comments, and pull requests of a fork, one read asks for,
// the most GitHub gives on a page.
const advisoryCommentsMax = "100"

// fetchAdvisoryComments sends the read and decodes the answer.
func (c *Client) fetchAdvisoryComments(ctx context.Context, tok Token, ref AdvisoryRef, etag string,
) (*AdvisoryComments, error) {
	path, err := ref.path()
	if err != nil {
		return nil, err
	}

	raw, header, err := c.do(ctx, tok, http.MethodGet, path+"/comments?per_page="+advisoryCommentsMax, nil, withETag(etag))
	if err != nil {
		return nil, fmt.Errorf("read the comments on %s: %w", ref, advisoryHidden(err))
	}

	var answer []restAdvisoryComment
	if err = json.Unmarshal(raw, &answer); err != nil {
		return nil, fmt.Errorf("%w: decode the comments on %s: %w", ErrMalformedResponse, ref, err)
	}

	out := &AdvisoryComments{Comments: make([]AdvisoryComment, 0, len(answer)), ETag: header.Get("ETag")}
	for i := range answer {
		out.Comments = append(out.Comments, answer[i].comment())
	}

	return out, nil
}

// fetchForkPulls sends the read and decodes the answer.
func (c *Client) fetchForkPulls(ctx context.Context, tok Token, fork repo.Name, etag string) (*ForkPulls, error) {
	if !fork.Valid() || !advisoryFork(fork) {
		return nil, fmt.Errorf("%w: %q is no advisory's private fork", ErrInvalidItemRef, fork.String())
	}

	path := "/repos/" + url.PathEscape(fork.Owner) + "/" + url.PathEscape(fork.Repo) +
		"/pulls?state=all&per_page=" + advisoryCommentsMax

	raw, header, err := c.do(ctx, tok, http.MethodGet, path, nil, withETag(etag))
	if err != nil {
		return nil, fmt.Errorf("read the pull requests of %s: %w", fork, advisoryHidden(err))
	}

	var answer []struct {
		Number   int        `json:"number"`
		Title    string     `json:"title"`
		HTMLURL  string     `json:"html_url"`
		State    string     `json:"state"`
		Draft    bool       `json:"draft"`
		MergedAt *time.Time `json:"merged_at"`
		Head     struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}

	if err = json.Unmarshal(raw, &answer); err != nil {
		return nil, fmt.Errorf("%w: decode the pull requests of %s: %w", ErrMalformedResponse, fork, err)
	}

	out := &ForkPulls{Pulls: make([]ForkPull, 0, len(answer)), ETag: header.Get("ETag")}

	for _, p := range answer {
		pull := ForkPull{Number: p.Number, Title: p.Title, URL: p.HTMLURL, Head: p.Head.SHA, Open: p.State == "open", Draft: p.Draft}
		if p.MergedAt != nil {
			pull.MergedAt = p.MergedAt.UTC()
		}

		out.Pulls = append(out.Pulls, pull)
	}

	return out, nil
}

// patchAdvisory sends one change of the advisory ref, change its fields and verb what it
// does to it, and decodes the advisory GitHub answers with.
func (c *Client) patchAdvisory(ctx context.Context, tok Token, ref AdvisoryRef, verb string, change map[string]any,
) (*RepoAdvisory, error) {
	path, err := ref.path()
	if err != nil {
		return nil, err
	}

	body, err := json.Marshal(change)
	if err != nil {
		return nil, fmt.Errorf("encode the change of %s: %w", ref, err)
	}

	raw, err := c.edit(ctx, tok, http.MethodPatch, path, body)
	if err != nil {
		return nil, refusedAs(ref, fmt.Errorf("%s %s: %w", verb, ref, advisoryHidden(err)), refusal{
			missed: "nothing changed", verb: verb, unsaid: "it takes an admin or a security manager of the repository",
		})
	}

	return decodeAdvisory(ref, raw, "")
}

// addAdvisoryComment checks the comment, sends it, and decodes the one GitHub made.
func (c *Client) addAdvisoryComment(ctx context.Context, tok Token, ref AdvisoryRef, body string) (*AdvisoryComment, error) {
	path, err := ref.path()
	if err != nil {
		return nil, err
	}

	if err = validateBody(body, true); err != nil {
		return nil, err
	}

	payload, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		return nil, fmt.Errorf("encode the comment: %w", err)
	}

	raw, err := c.edit(ctx, tok, http.MethodPost, path+"/comments", payload)
	if err != nil {
		return nil, refusedAs(ref, fmt.Errorf("comment on %s: %w", ref, advisoryHidden(err)), refusal{
			missed: "your comment wasn't posted", verb: "take your comment on",
			unsaid: "your account may not be allowed to comment on it",
		})
	}

	var answer restAdvisoryComment
	if err = json.Unmarshal(raw, &answer); err != nil {
		return nil, fmt.Errorf("%w: decode the comment on %s: %w", ErrMalformedResponse, ref, err)
	}

	out := answer.comment()

	return &out, nil
}

// advisoryHidden marks err as ErrAdvisoryHidden when GitHub answered that it doesn't show the
// account an advisory or its fork, or won't let it at one: 404 or 403, for want of a scope
// (a *ScopeError) or of the access. A 304, a rate limit, a token GitHub refused, and any other
// answer are err as it is.
func advisoryHidden(err error) error {
	status, ok := errors.AsType[*StatusError](err)
	if !ok || IsBadCredentials(err) || RateLimited(err) {
		return err
	}

	if status.StatusCode != http.StatusForbidden && status.StatusCode != http.StatusNotFound {
		return err
	}

	if accepted, missing := status.MissingScope(); missing {
		return fmt.Errorf("%w: %w", ErrAdvisoryHidden, &ScopeError{Accepted: accepted, Err: err})
	}

	return fmt.Errorf("%w: %w", ErrAdvisoryHidden, err)
}
