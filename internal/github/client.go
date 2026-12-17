package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

const (
	// DefaultBaseURL is GitHub's public API.
	DefaultBaseURL = "https://api.github.com"

	// defaultTimeout bounds one API call when the caller's context has no deadline.
	defaultTimeout = 30 * time.Second

	// maxResponseBytes caps how much of a response is read. A full inbox is a few
	// hundred kilobytes.
	maxResponseBytes = 8 << 20

	// maxMessageRunes caps how much of an API error message is kept.
	maxMessageRunes = 300

	// scopesHeader carries a classic OAuth token's granted scopes, and
	// acceptedScopesHeader the scopes the request it answers is taken with.
	scopesHeader         = "X-OAuth-Scopes"
	acceptedScopesHeader = "X-Accepted-OAuth-Scopes"

	// unreachableMessage is what the user is told about a request GitHub never answered.
	unreachableMessage = "Could not reach GitHub. Check your internet connection, then try again."

	typePullRequest = "PullRequest"
	typeIssue       = "Issue"

	// typeBot is the GraphQL type of an author that is a GitHub App or bot, typeUser of one
	// that is a person, and typeTeam of a team asked to review.
	typeBot  = "Bot"
	typeUser = "User"
	typeTeam = "Team"

	// errorInsufficientScopes is GitHub's error type for a field the token's scopes do
	// not reach, such as an issue's projects without the read:project scope.
	errorInsufficientScopes = "INSUFFICIENT_SCOPES"
)

// An item's state, as GitHub reports it. MERGED is for pull requests only.
const (
	StateOpen   = "OPEN"
	StateClosed = "CLOSED"
	StateMerged = "MERGED"
)

var (
	// ErrGraphQL is returned when a GraphQL response carries errors.
	ErrGraphQL = errors.New("the GitHub GraphQL API returned errors")

	// ErrUnexpectedStatus matches a *StatusError with errors.Is.
	ErrUnexpectedStatus = errors.New("unexpected response status from the GitHub API")

	// ErrMalformedResponse is returned for a response body that can't be used.
	ErrMalformedResponse = errors.New("malformed response from the GitHub API")

	// ErrResponseTooLarge is returned, with ErrMalformedResponse, for a response larger
	// than the client reads, so a read that can ask for less, as the issue sheet's can,
	// asks again.
	ErrResponseTooLarge = errors.New("the GitHub API response is too large")
)

// StatusError is a non-2xx response from the GitHub API.
type StatusError struct {
	StatusCode int
	Message    string

	// RetryAfter is how long GitHub asked the app to wait before trying again (its
	// Retry-After header), or 0 when it did not say.
	RetryAfter time.Duration

	// Scopes is the token's scopes as the answer reported them (X-OAuth-Scopes), and
	// AcceptedScopes the scopes GitHub takes the request with, any one of them
	// (X-Accepted-OAuth-Scopes); each "" when the answer didn't say, as for a token that
	// reports no scopes. MissingScope reads them; neither is in Error.
	Scopes         string
	AcceptedScopes string
}

// Error describes the status, GitHub's message, and a hint for a rejected token.
func (e *StatusError) Error() string {
	msg := fmt.Sprintf("the GitHub API returned HTTP %d", e.StatusCode)
	if e.Message != "" {
		msg += ": " + e.Message
	}

	if e.StatusCode == http.StatusUnauthorized {
		msg += " (run gh auth login)"
	}

	return msg
}

// Is reports whether target is ErrUnexpectedStatus.
func (e *StatusError) Is(target error) bool {
	return target == ErrUnexpectedStatus
}

// Client calls the GitHub REST and GraphQL APIs.
type Client struct {
	// BaseURL is the API root, without a trailing slash. Tests point it at a local server.
	BaseURL string

	// HTTP sends the requests.
	HTTP *http.Client

	// UserAgent identifies the app to GitHub.
	UserAgent string

	// AvatarHost is the only host FetchAvatar downloads from, as host or host:port. It
	// defaults to DefaultAvatarHost; tests point it at a local server.
	AvatarHost string

	// StatusHosts are the only hosts FetchStatus reads a status page from, as host or
	// host:port; a read may be redirected only on its own host. They default to
	// DefaultStatusHosts; tests point them at a local server.
	StatusHosts []string

	// DownloadHosts are the only hosts DownloadAsset downloads from, and may be redirected
	// to, as host or host:port. They default to DefaultDownloadHosts; tests point them at a
	// local server.
	DownloadHosts []string

	// stall is how long a download may go without a byte; tests shorten it.
	stall time.Duration

	// Rates hears the budget reading every API response carries, and what its request
	// spent, so the app's view of the budgets follows every call it makes. Nil hears none.
	Rates RateObserver

	// Writes paces the edits the client sends GitHub (see edits.go). Nil lets every edit
	// go.
	Writes WriteGate

	// Chores paces the chore lane's notification writes, apart from the edits and more
	// slowly (see edits.go). Nil refuses every chore.
	Chores ChoreGate

	// Logger hears every API request do sends and GitHub's answer (requestlog.go): each at
	// Debug, and a failure at the level it calls for, with what GitHub said and its ID for
	// the request. It never hears the token. Nil logs nowhere.
	Logger *slog.Logger
}

// NewClient returns a client for GitHub's public API that identifies itself with the
// app's slug and version.
func NewClient(version string) *Client {
	if version == "" {
		version = "dev"
	}

	return &Client{
		BaseURL:    DefaultBaseURL,
		HTTP:       &http.Client{Timeout: defaultTimeout},
		UserAgent:  brand.Slug + "/" + version,
		AvatarHost: DefaultAvatarHost,

		StatusHosts:   DefaultStatusHosts(),
		DownloadHosts: DefaultDownloadHosts(),
	}
}

// FetchInbox runs the batched inbox query: one POST to /graphql. The result includes the
// token's X-OAuth-Scopes header for CheckScopes. FetchInboxSplit reads the same with each
// search in a request of its own.
func (c *Client) FetchInbox(ctx context.Context, tok Token) (*Inbox, error) {
	inbox, err := c.fetchInbox(ctx, tok)

	return inbox, Redact(err, tok)
}

// FetchInboxSplit reads what FetchInbox reads, with each of the inbox's searches in a
// request of its own, sent side by side, the viewer in the first: four POSTs to /graphql,
// a point each, where FetchInbox's one costs one point in all. GitHub cuts off a request
// that runs past about 10 seconds (TimedOut), and the four searches in one request take
// longer than any one of them, so while GitHub's search runs slow, the batched query can
// run past the cut where each search alone stays well under it, and this read takes only
// as long as its slowest search: measured in December 2026, the batched query took 6 to
// 8 seconds and then failed at 10.8, while the four side by side took 5.2.
//
// It fails when any of its requests does, stopping the rest: an inbox read in part would
// drop every item the missing search returns. Its RateLimit is the latest of the
// requests' readings, with Cost the sum of theirs, and OAuthScopes is the first
// request's X-OAuth-Scopes header.
func (c *Client) FetchInboxSplit(ctx context.Context, tok Token) (*Inbox, error) {
	inbox, err := c.fetchInboxSplit(ctx, tok)

	return inbox, Redact(err, tok)
}

// FetchRateLimits reads the REST, GraphQL, and search budgets from GET /rate_limit, which
// does not count against them.
func (c *Client) FetchRateLimits(ctx context.Context, tok Token) (*RateLimits, error) {
	limits, err := c.fetchRateLimits(ctx, tok)

	return limits, Redact(err, tok)
}

// fetchInbox sends the query and decodes the response. Any GraphQL error fails it.
func (c *Client) fetchInbox(ctx context.Context, tok Token) (*Inbox, error) {
	resp, header, err := postGraphQL[graphQLData](ctx, c, tok, "inbox", graphQLRequest{Query: inboxQuery}, anyError)
	if err != nil {
		return nil, err
	}

	inbox := resp.Data.inbox()
	inbox.OAuthScopes = header.Get(scopesHeader)

	return inbox, nil
}

// inboxPart is one of FetchInboxSplit's answers: its data and its headers.
type inboxPart struct {
	data   *graphQLData
	header http.Header
}

// fetchInboxSplit sends inboxSplitQueries side by side and merges their answers.
func (c *Client) fetchInboxSplit(ctx context.Context, tok Token) (*Inbox, error) {
	parts := make([]inboxPart, len(inboxSplitQueries))

	g, gctx := errgroup.WithContext(ctx)

	for i, query := range inboxSplitQueries {
		g.Go(func() error {
			resp, header, err := postGraphQL[graphQLData](gctx, c, tok, "inbox", graphQLRequest{Query: query}, anyError)
			if err != nil {
				return err
			}

			parts[i] = inboxPart{data: resp.Data, header: header}

			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}

	merged := graphQLData{Viewer: parts[0].data.Viewer}

	var rate QueryRate

	for i, s := range inboxSearches {
		*s.field(&merged) = *s.field(parts[i].data)

		reading := parts[i].data.RateLimit.queryRate()
		cost := rate.Cost + reading.Cost

		if i == 0 || reading.Later(rate) {
			rate = reading
		}

		rate.Cost = cost
	}

	inbox := merged.inbox()
	inbox.RateLimit = rate
	inbox.OAuthScopes = parts[0].header.Get(scopesHeader)

	return inbox, nil
}

// fatalError decides whether one GraphQL error fails a query, given whether the response
// carried data too.
type fatalError func(e graphQLError, hasData bool) bool

// anyError fails a query on any GraphQL error.
func anyError(graphQLError, bool) bool { return true }

// unlessData fails a query on GraphQL errors only when no data came back: errors with
// data are about single nodes, which come back null.
func unlessData(_ graphQLError, hasData bool) bool { return !hasData }

// unlessNotFound fails a query on any GraphQL error but GitHub's not-found, which only
// leaves the node it is about unanswered.
func unlessNotFound(e graphQLError, _ bool) bool { return e.Type != errorNotFound }

// ErrMutationAsQuery is returned when a GraphQL mutation is sent as a query: a mutation
// changes GitHub, so it goes only through mutate, which the WriteGate paces.
var ErrMutationAsQuery = errors.New("a GraphQL mutation can only be sent as an edit")

// postGraphQL sends one GraphQL query, named name in errors, and decodes its response
// into data of type T. The query fails when the response cannot be read, when fatal says
// one of its errors does, and otherwise when it has no data. The returned response keeps
// the errors fatal let through. It costs what the response's rateLimit reports, and
// refuses a mutation, which only mutate sends.
func postGraphQL[T any](
	ctx context.Context, c *Client, tok Token, name string, req graphQLRequest, fatal fatalError,
) (*graphQLResponse[T], http.Header, error) {
	if isMutation(req.Query) {
		return nil, nil, fmt.Errorf("send the %s query: %w", name, ErrMutationAsQuery)
	}

	return sendGraphQL[T](ctx, c, tok, name, req, fatal, queryCost)
}

// isMutation reports whether a GraphQL document is a mutation.
func isMutation(document string) bool {
	return strings.HasPrefix(strings.TrimSpace(document), "mutation")
}

// sendGraphQL sends one GraphQL request, as postGraphQL describes, and counts what it
// spent with cost, which reads the response: a query reports its own cost, while a
// mutation cannot select one. Only postGraphQL and mutate call it.
func sendGraphQL[T any](
	ctx context.Context, c *Client, tok Token, name string, req graphQLRequest, fatal fatalError,
	cost func(raw []byte) int,
) (*graphQLResponse[T], http.Header, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, nil, fmt.Errorf("encode the %s query: %w", name, err)
	}

	mutation := isMutation(req.Query)

	raw, header, err := c.do(ctx, tok, http.MethodPost, graphQLPath, body, withQuery(name, mutation))
	if err != nil {
		return nil, nil, err
	}

	c.observe(ctx, header, cost(raw))

	var resp graphQLResponse[T]
	if err = json.Unmarshal(raw, &resp); err != nil {
		err = fmt.Errorf("%w: decode the %s response: %w", ErrMalformedResponse, name, endedEarly(raw, err))
		c.logUndecoded(ctx, name, mutation, header, len(raw), err)

		return nil, nil, err
	}

	if len(resp.Errors) > 0 {
		failed := slices.ContainsFunc(resp.Errors, func(e graphQLError) bool { return fatal(e, resp.Data != nil) })
		c.logGraphQLErrors(ctx, name, mutation, failed, header, resp.Errors)

		if failed {
			return nil, nil, graphQLErr(resp.Errors)
		}
	}

	if resp.Data == nil {
		return nil, nil, fmt.Errorf("%w: the %s response has no data", ErrMalformedResponse, name)
	}

	return &resp, header, nil
}

// errCutShort is an answer to a query whose JSON ended before it was whole, an empty
// answer included: GitHub, now and then, gives up on a heavy query part way through its
// answer, with a 200 rather than a 502.
var errCutShort = errors.New("the answer ended before it was whole")

// endedEarly is err, raw's failure to decode, marked as errCutShort when raw ended before
// its JSON did, so a caller can tell a cut-short answer from one that isn't JSON at all: a
// decoder reads io.EOF from an empty answer and io.ErrUnexpectedEOF from a value cut short.
func endedEarly(raw []byte, err error) error {
	var value json.RawMessage

	if read := json.NewDecoder(bytes.NewReader(raw)).Decode(&value); errors.Is(read, io.EOF) || errors.Is(read, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: %w", errCutShort, err)
	}

	return err
}

// ErrNotModified is returned for a GET sent with an earlier answer's ETag (withETag) that
// GitHub answered 304 Not Modified: what that GET would answer is as it was in the
// earlier answer, and the request cost nothing. The error do returns carries the 304's
// headers (notModifiedError).
var ErrNotModified = errors.New("not modified since the last answer")

// notModifiedError is a conditional GET GitHub answered 304 Not Modified. It matches
// ErrNotModified, and keeps the answer's headers, such as its ETag and X-Poll-Interval.
type notModifiedError struct {
	header http.Header
}

// Error says the answer is as it was.
func (e *notModifiedError) Error() string {
	return ErrNotModified.Error()
}

// Is reports whether target is ErrNotModified.
func (e *notModifiedError) Is(target error) bool {
	return target == ErrNotModified
}

// requestOption changes one request do sends.
type requestOption func(*requestOptions)

// requestOptions are what a request's options set.
type requestOptions struct {
	// etag is the ETag an earlier answer to the same GET carried, sent as If-None-Match.
	etag string

	// name is a GraphQL request's name, which the log gives it, and mutation marks a
	// mutation, a write, whose failure the log tells as one (withQuery).
	name     string
	mutation bool
}

// readOptions applies opts.
func readOptions(opts []requestOption) requestOptions {
	var o requestOptions
	for _, opt := range opts {
		opt(&o)
	}

	return o
}

// withQuery names the GraphQL request name in the log, and marks it as a mutation, a
// write, when mutation is true.
func withQuery(name string, mutation bool) requestOption {
	return func(o *requestOptions) { o.name, o.mutation = name, mutation }
}

// withETag sends a GET with If-None-Match: etag, the ETag an earlier answer to it carried,
// so GitHub answers 304 Not Modified, which costs nothing, while what it would send still
// carries that ETag. Measured in November 2026, github.com answered If-Modified-Since with
// a 200 that was charged, and If-None-Match with a free 304, so the client sends the ETag
// alone. An etag that isn't one (validETag) is left out, and the GET is sent as a plain
// one. A request with any other method never sends it.
func withETag(etag string) requestOption {
	return func(o *requestOptions) { o.etag = etag }
}

// maxETagLen caps the ETag a request sends back.
const maxETagLen = 256

// validETag reports whether s is an entity tag as HTTP defines one, weak or strong: an
// optional W/, then a quoted string of visible ASCII without a quote, as GitHub sends
// (W/"b5ff…" on a 200, "b5ff…" on a 304). Nothing else reaches a request's header.
func validETag(s string) bool {
	s = strings.TrimPrefix(s, "W/")
	if len(s) < 2 || len(s) > maxETagLen || s[0] != '"' || s[len(s)-1] != '"' {
		return false
	}

	for i := 1; i < len(s)-1; i++ {
		if c := s[i]; c <= ' ' || c == '"' || c > '~' {
			return false
		}
	}

	return true
}

// ifNoneMatch is the If-None-Match a request with method sends, given its options: the
// ETag withETag set, on a GET, when it is one; "" for none.
func ifNoneMatch(method string, o requestOptions) string {
	if method != http.MethodGet || !validETag(o.etag) {
		return ""
	}

	return o.etag
}

// setHeaders sets a request's headers: the token, the media type, the user agent, the
// body's type when it has one, and etag as If-None-Match unless it is "".
func (c *Client) setHeaders(h http.Header, tok Token, hasBody bool, etag string) {
	h.Set("Authorization", "Bearer "+tok.Reveal())
	h.Set("Accept", "application/vnd.github+json")
	h.Set("User-Agent", c.UserAgent)

	if hasBody {
		h.Set("Content-Type", "application/json")
	}

	if etag != "" {
		h.Set("If-None-Match", etag)
	}
}

// answerSpend is what an answer to a request to path spent: restSpend, but nothing for a
// 304 to a conditional GET, which leaves the budget's used count as it was.
func answerSpend(path string, notModified bool) int {
	if notModified {
		return 0
	}

	return restSpend(path)
}

// do sends one authenticated request and returns the body of a 2xx response. A GET sent
// withETag that GitHub answers 304 Not Modified returns a notModifiedError instead, and
// spends nothing; any other answer that isn't 2xx is a *StatusError. The client's Logger
// hears the request and its answer, or that it got none.
func (c *Client) do(
	ctx context.Context, tok Token, method, path string, body []byte, opts ...requestOption,
) ([]byte, http.Header, error) {
	if tok.IsZero() {
		return nil, nil, errLoggedOut()
	}

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL()+path, reader)
	if err != nil {
		return nil, nil, fmt.Errorf("build the GitHub API request: %w", err)
	}

	o := readOptions(opts)
	etag := ifNoneMatch(method, o)
	c.setHeaders(req.Header, tok, body != nil, etag)

	sent := newLoggedRequest(method, path, o)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		err = unreachable(ctx, fmt.Errorf("call the GitHub API: %w", err))
		c.logNoAnswer(ctx, sent, err)

		return nil, nil, err
	}

	defer func() { _ = resp.Body.Close() }()

	// Every answer counts against a budget, a refusal included, and says what is left.
	notModified := etag != "" && resp.StatusCode == http.StatusNotModified
	c.observe(ctx, resp.Header, answerSpend(path, notModified))

	data, err := c.readAnswer(ctx, resp, path)
	if err != nil {
		c.logUnread(ctx, sent, resp, err)

		return nil, nil, err
	}

	if notModified {
		c.logAnswer(ctx, sent, resp, nil, nil)

		return nil, nil, &notModifiedError{header: resp.Header}
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		failed := &StatusError{
			StatusCode: resp.StatusCode, Message: apiMessage(data), RetryAfter: retryAfter(resp.Header),
			Scopes: resp.Header.Get(scopesHeader), AcceptedScopes: resp.Header.Get(acceptedScopesHeader),
		}
		c.logAnswer(ctx, sent, resp, data, failed)

		return nil, nil, failed
	}

	c.logAnswer(ctx, sent, resp, data, nil)

	return data, resp.Header, nil
}

// readAnswer reads the body of the answer to a request to path, sent under ctx. A query
// GitHub answered cost at least a point, which an answer too large to read can't report,
// as sendGraphQL would have read it to, so that point is counted here.
func (c *Client) readAnswer(ctx context.Context, resp *http.Response, path string) ([]byte, error) {
	data, err := readBody(resp.Body)
	if err != nil && path == graphQLPath && errors.Is(err, ErrResponseTooLarge) {
		c.observe(ctx, resp.Header, minQueryCost)
	}

	return data, err
}

// retryAfter reads a response's Retry-After header, which GitHub sends in whole seconds,
// or returns 0 when there is none it can read.
func retryAfter(h http.Header) time.Duration {
	seconds, err := strconv.Atoi(strings.TrimSpace(h.Get("Retry-After")))
	if err != nil || seconds <= 0 {
		return 0
	}

	return time.Duration(seconds) * time.Second
}

// unreachable gives err, a request that got no answer, a message for the user, unless
// ctx ended: a caller that gave up is not told GitHub is down, nor is one whose request an
// offline client refused (Offline), which says so itself.
func unreachable(ctx context.Context, err error) error {
	if ctx.Err() != nil || errors.Is(err, ErrOffline) {
		return err
	}

	return uierr.New(unreachableMessage, err)
}

// baseURL returns the configured API root without a trailing slash.
func (c *Client) baseURL() string {
	if c.BaseURL == "" {
		return DefaultBaseURL
	}

	return strings.TrimRight(c.BaseURL, "/")
}

// httpClient returns the configured HTTP client, or a default one with a timeout.
func (c *Client) httpClient() *http.Client {
	if c.HTTP == nil {
		return &http.Client{Timeout: defaultTimeout}
	}

	return c.HTTP
}

// readBody reads a response body up to maxResponseBytes.
func readBody(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read the GitHub API response: %w", err)
	}

	if len(data) > maxResponseBytes {
		return nil, fmt.Errorf("%w: %w: more than %d bytes", ErrMalformedResponse, ErrResponseTooLarge, maxResponseBytes)
	}

	return data, nil
}

// apiMessage extracts GitHub's error message from a JSON error body, with the messages of
// its errors array after it: a refused write's useful words are there, as in "Validation
// Failed: Can not approve your own pull request". An entry is a string, or an object with
// a message, or else a code and a field.
func apiMessage(data []byte) string {
	var body struct {
		Message string            `json:"message"`
		Errors  []json.RawMessage `json:"errors"`
	}

	if json.Unmarshal(data, &body) != nil {
		return ""
	}

	details := make([]string, 0, len(body.Errors))

	for _, raw := range body.Errors {
		if detail := errorDetail(raw); detail != "" && !strings.EqualFold(detail, body.Message) {
			details = append(details, detail)
		}
	}

	switch {
	case len(details) == 0:
		return truncate(body.Message)
	case body.Message == "":
		return truncate(strings.Join(details, "; "))
	default:
		return truncate(body.Message + ": " + strings.Join(details, "; "))
	}
}

// errorDetail reads one entry of a REST error's errors array: a string, an object's
// message, or else its code and field, as in "missing_field: body"; "" for anything else.
func errorDetail(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}

	var entry struct {
		Message string `json:"message"`
		Code    string `json:"code"`
		Field   string `json:"field"`
	}

	if json.Unmarshal(raw, &entry) != nil {
		return ""
	}

	switch {
	case entry.Message != "":
		return strings.TrimSpace(entry.Message)
	case entry.Code != "" && entry.Field != "":
		return entry.Code + ": " + entry.Field
	default:
		return entry.Code
	}
}

// truncate collapses whitespace and keeps at most maxMessageRunes of a message, ending
// one that was cut with an ellipsis.
func truncate(msg string) string {
	return textutil.Truncate(strings.Join(strings.Fields(msg), " "), maxMessageRunes+1)
}

// Inbox is the decoded result of the batched inbox query.
type Inbox struct {
	// Viewer is the token's account.
	Viewer Viewer

	ReviewRequested SearchResult
	Authored        SearchResult
	Assigned        SearchResult

	// Reviewed are the open pull requests the viewer reviewed and didn't open, the most
	// recently updated first, each with its head commit and the viewer's own verdict. It is
	// never a list by itself: the inbox lists one only when it was pushed to since the
	// viewer requested changes.
	Reviewed SearchResult

	// RateLimit is the GraphQL budget after this query, including its cost.
	RateLimit QueryRate

	// OAuthScopes is the response's X-OAuth-Scopes header ("" when absent).
	OAuthScopes string
}

// Viewer is the account a token belongs to.
type Viewer struct {
	// Login is the account's username.
	Login string

	// Name is the profile's display name ("" when the profile sets none).
	Name string

	// URL is the account's profile page on GitHub.
	URL string

	// AvatarURL is the profile picture on GitHub's avatar host. FetchAvatar downloads it.
	AvatarURL string
}

// SearchResult is one aliased search: the total match count and the items returned.
type SearchResult struct {
	// IssueCount is GitHub's total match count, which can exceed len(Items).
	IssueCount int
	Items      []Item
}

// Item is one pull request or issue from a search.
type Item struct {
	IsPR      bool
	NodeID    string
	Number    int
	Title     string
	URL       string
	CreatedAt time.Time
	UpdatedAt time.Time

	// State is StateOpen, StateClosed, or StateMerged, and "" when GitHub did not say.
	State string

	// ClosedAt is when a closed or merged item closed, as a routine's search reads it; zero
	// while it is open, and for a read that doesn't ask.
	ClosedAt time.Time

	// IsDraft and HeadRef are set for pull requests only.
	IsDraft bool
	HeadRef string

	AuthorLogin string

	// AuthorType is the author's GraphQL type: User for a person, Bot for a GitHub App
	// or bot, or another actor type such as Mannequin.
	AuthorType string

	// AuthorAvatarURL is a bot author's picture, on the avatar host, as GitHub gave it,
	// for a read that asks (ItemFields); "" for every other author, whose picture is
	// fetched by login, and for a read that doesn't ask, as a routine's watched search.
	AuthorAvatarURL string

	// AuthorAssociation is the author's relationship to the repository (OWNER, MEMBER,
	// COLLABORATOR, CONTRIBUTOR, NONE, ...).
	AuthorAssociation string

	// IsCrossRepository reports a pull request opened from another repository (a fork).
	IsCrossRepository bool

	RepoOwner string
	RepoName  string

	// Repo describes the item's repository.
	Repo Repository

	// HeadOID is a pull request's head commit, and Verdict the viewer's own standing review
	// of it, nil with none: the reviewed search reads both (as the review sheet's read
	// does), and the other searches neither, so both are zero for an item they read.
	HeadOID string
	Verdict *Verdict
}

// PushedSinceChanges reports a pull request the viewer requested changes of at a commit
// other than its head: one pushed to since, a rebase or an Update branch included.
func (i Item) PushedSinceChanges() bool {
	v := i.Verdict

	return i.IsPR && v.ChangesRequested() && v.Commit != "" && i.HeadOID != "" && !strings.EqualFold(v.Commit, i.HeadOID)
}

// Ref names the item: its repository, number, and kind.
func (i Item) Ref() item.Ref {
	kind := item.KindIssue
	if i.IsPR {
		kind = item.KindPR
	}

	return item.Ref{Repo: repo.Name{Owner: i.RepoOwner, Repo: i.RepoName}, Number: i.Number, Kind: kind}
}

// Repository is what the inbox query reads about an item's repository: its identity, its
// state, its merge settings, and the viewer's access to it.
type Repository struct {
	// NodeID is the repository's GraphQL ID, which survives a rename.
	NodeID string

	Description string

	// Visibility is PUBLIC, PRIVATE, or INTERNAL.
	Visibility string

	IsArchived bool

	// ArchivedAt is when the repository was archived; zero when it is not.
	ArchivedAt time.Time

	// IsDisabled and IsLocked report a repository that cannot be used: disabled by
	// GitHub, or locked, for instance while it migrates (LockReason says why).
	IsDisabled bool
	IsLocked   bool
	LockReason string

	// IsFork reports a fork, and Parent is the "owner/name" it was made from ("" when the
	// viewer cannot see the parent).
	IsFork bool
	Parent string

	// DefaultBranch is the default branch's name ("" for an empty repository).
	DefaultBranch string

	// ViewerPermission is the viewer's access: ADMIN, MAINTAIN, WRITE, TRIAGE, or READ.
	ViewerPermission string

	// ViewerMergeMethod is the merge method GitHub offers the viewer first: MERGE,
	// SQUASH, or REBASE.
	ViewerMergeMethod string

	MergeCommitAllowed  bool
	SquashMergeAllowed  bool
	RebaseMergeAllowed  bool
	AutoMergeAllowed    bool
	DeleteBranchOnMerge bool
	AllowUpdateBranch   bool

	// Language is the primary language's name, and LanguageColor its "#rrggbb" color in
	// lower case; both "" when GitHub detected none.
	Language      string
	LanguageColor string

	// PushedAt is the last push to any branch; zero when unknown.
	PushedAt time.Time
}

// CanWrite reports that permission, the viewer's access to a repository as GitHub names it
// (Repo.ViewerPermission), is write access or more: ADMIN, MAINTAIN, or WRITE.
func CanWrite(permission string) bool {
	switch permission {
	case "ADMIN", "MAINTAIN", "WRITE":
		return true
	default:
		return false
	}
}

// Closed reports an item closed or merged. An item whose state is unknown is not.
func (i Item) Closed() bool {
	return i.State == StateClosed || i.State == StateMerged
}

// QueryRate is the GraphQL budget reported by the query itself.
type QueryRate struct {
	Cost      int
	Limit     int
	Remaining int
	Used      int
	ResetAt   time.Time
}

// Later reports whether r was read after o: in a later window, or in the same window with
// more used (or, used alike, less left), since used only grows within a window. Requests
// sent side by side answer in any order, so the last to answer is not always the latest
// reading.
func (r QueryRate) Later(o QueryRate) bool {
	if !r.ResetAt.Equal(o.ResetAt) {
		return r.ResetAt.After(o.ResetAt)
	}

	return r.Used > o.Used || (r.Used == o.Used && r.Remaining < o.Remaining)
}

// graphQLRequest is a GraphQL request body.
type graphQLRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables,omitempty"`
}

// graphQLResponse is a GraphQL response body: the query's data object, null when the
// query failed, and its errors.
type graphQLResponse[T any] struct {
	Data   *T             `json:"data"`
	Errors []graphQLError `json:"errors"`
}

// graphQLErr joins a response's error messages under ErrGraphQL.
func graphQLErr(errs []graphQLError) error {
	msgs := make([]string, 0, len(errs))
	for _, e := range errs {
		msgs = append(msgs, e.Message)
	}

	return &queryError{
		message: truncate(strings.Join(msgs, "; ")), scopes: scopeRefused(errs), limited: hasErrorType(errs, errorRateLimited),
		internal: internalFailure(errs),
	}
}

// errorInternal is GitHub's error type for a failure of its own while it ran a query, and
// internalWords the words GitHub's own failure starts with when it gives no type: "Something
// went wrong while executing your query on <time>. Please include `<request ID>` when
// reporting this issue."
const (
	errorInternal = "INTERNAL"
	internalWords = "Something went wrong while executing your query"
)

// internalFailure reports whether any of errs is GitHub failing of its own while it ran the
// query, rather than refusing it.
func internalFailure(errs []graphQLError) bool {
	return slices.ContainsFunc(errs, func(e graphQLError) bool {
		return e.Type == errorInternal || strings.HasPrefix(e.Message, internalWords)
	})
}

// hasErrorType reports whether any of errs has GitHub's error type kind.
func hasErrorType(errs []graphQLError, kind string) bool {
	for _, e := range errs {
		if e.Type == kind {
			return true
		}
	}

	return false
}

// queryError is the errors a GraphQL response failed a query with. It matches ErrGraphQL.
type queryError struct {
	// message is the errors' messages, joined.
	message string

	// scopes reports that one of the errors is GitHub refusing a field the token's scopes
	// do not reach.
	scopes bool

	// limited reports that one of the errors is GitHub refusing the request for its rate
	// limits.
	limited bool

	// internal reports that one of the errors is GitHub failing of its own while it ran the
	// query (internalFailure), which a later try may well not meet.
	internal bool
}

// Error says the query failed, and GitHub's messages.
func (e *queryError) Error() string {
	return ErrGraphQL.Error() + ": " + e.message
}

// Is reports whether target is ErrGraphQL, or ErrScopeRefused for errors one of which is
// GitHub refusing a field for want of a scope.
func (e *queryError) Is(target error) bool {
	return target == ErrGraphQL || (e.scopes && target == ErrScopeRefused)
}

// refusedForScope reports a query that failed because the token lacks a scope one of its
// fields needs.
func refusedForScope(err error) bool {
	failed, ok := errors.AsType[*queryError](err)

	return ok && failed.scopes
}

// resendWithoutProjects sends a read with opts and, when GitHub refuses the projects opts
// asks for, for want of a scope, sends it once more with only the projects left out, so
// whatever else opts asks for, as FetchDetails' repository, is still read. refused marks
// the second answer as read without the projects. A read that succeeds, fails any other
// way, or never asked for the projects is sent once.
func resendWithoutProjects[T any](opts DetailOptions, send func(DetailOptions) (*T, error), refused func(*T)) (*T, error) {
	answer, err := send(opts)
	if !opts.Projects || !refusedForScope(err) {
		return answer, err
	}

	opts.Projects = false

	if answer, err = send(opts); err != nil {
		return nil, err
	}

	refused(answer)

	return answer, nil
}

// scopeRefused reports whether any of errs is GitHub refusing a field for want of a scope.
func scopeRefused(errs []graphQLError) bool {
	return hasErrorType(errs, errorInsufficientScopes)
}

// graphQLError is one entry of a GraphQL errors array. Type is GitHub's error type,
// such as NOT_FOUND, when it gives one, and Path the field it is about, from the query's
// top, as in ["w2", "nodes"], when it is about one.
type graphQLError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Path    []any  `json:"path"`
}

// top returns the top-level field, or alias, the error is about, "" when it names none.
func (e graphQLError) top() string {
	if len(e.Path) == 0 {
		return ""
	}

	name, _ := e.Path[0].(string)

	return name
}

// graphQLData is the inbox query's data object.
type graphQLData struct {
	Viewer          graphQLViewer    `json:"viewer"`
	ReviewRequested graphQLSearch    `json:"reviewRequested"`
	Authored        graphQLSearch    `json:"authored"`
	Assigned        graphQLSearch    `json:"assigned"`
	Reviewed        graphQLSearch    `json:"reviewed"`
	RateLimit       graphQLRateLimit `json:"rateLimit"`
}

// inbox converts the decoded data.
func (d *graphQLData) inbox() *Inbox {
	return &Inbox{
		Viewer: Viewer{
			Login:     d.Viewer.Login,
			Name:      d.Viewer.Name,
			URL:       d.Viewer.URL,
			AvatarURL: d.Viewer.AvatarURL,
		},
		ReviewRequested: d.ReviewRequested.result(),
		Authored:        d.Authored.result(),
		Assigned:        d.Assigned.result(),
		Reviewed:        d.Reviewed.result(),
		RateLimit:       d.RateLimit.queryRate(),
	}
}

// graphQLActor is a user, bot, or other actor. TypeName is only asked for on an item's
// author and a review's, AvatarURL only on an item's author that is a bot, and Name only on
// a review's author that is a person.
type graphQLActor struct {
	TypeName  string `json:"__typename"`
	Login     string `json:"login"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl"`
}

// graphQLViewer is the query's viewer object. Name is null when the profile sets none,
// which decodes to "".
type graphQLViewer struct {
	Login     string `json:"login"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	AvatarURL string `json:"avatarUrl"`
}

// graphQLRepository is an item's repository (the RepoFields fragment). GitHub's nulls
// decode to zero values.
type graphQLRepository struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Owner       graphQLActor `json:"owner"`
	Description string       `json:"description"`
	Visibility  string       `json:"visibility"`
	IsArchived  bool         `json:"isArchived"`
	ArchivedAt  time.Time    `json:"archivedAt"`
	IsDisabled  bool         `json:"isDisabled"`
	IsLocked    bool         `json:"isLocked"`
	LockReason  string       `json:"lockReason"`
	IsFork      bool         `json:"isFork"`
	Parent      *struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"parent"`
	DefaultBranchRef *struct {
		Name string `json:"name"`
	} `json:"defaultBranchRef"`
	ViewerPermission         string `json:"viewerPermission"`
	ViewerDefaultMergeMethod string `json:"viewerDefaultMergeMethod"`
	MergeCommitAllowed       bool   `json:"mergeCommitAllowed"`
	SquashMergeAllowed       bool   `json:"squashMergeAllowed"`
	RebaseMergeAllowed       bool   `json:"rebaseMergeAllowed"`
	AutoMergeAllowed         bool   `json:"autoMergeAllowed"`
	DeleteBranchOnMerge      bool   `json:"deleteBranchOnMerge"`
	AllowUpdateBranch        bool   `json:"allowUpdateBranch"`
	PrimaryLanguage          *struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	} `json:"primaryLanguage"`
	PushedAt time.Time `json:"pushedAt"`
}

// repository converts the repository object.
func (r *graphQLRepository) repository() Repository {
	out := Repository{
		NodeID:              r.ID,
		Description:         r.Description,
		Visibility:          r.Visibility,
		IsArchived:          r.IsArchived,
		ArchivedAt:          r.ArchivedAt.UTC(),
		IsDisabled:          r.IsDisabled,
		IsLocked:            r.IsLocked,
		LockReason:          r.LockReason,
		IsFork:              r.IsFork,
		ViewerPermission:    r.ViewerPermission,
		ViewerMergeMethod:   r.ViewerDefaultMergeMethod,
		MergeCommitAllowed:  r.MergeCommitAllowed,
		SquashMergeAllowed:  r.SquashMergeAllowed,
		RebaseMergeAllowed:  r.RebaseMergeAllowed,
		AutoMergeAllowed:    r.AutoMergeAllowed,
		DeleteBranchOnMerge: r.DeleteBranchOnMerge,
		AllowUpdateBranch:   r.AllowUpdateBranch,
		PushedAt:            r.PushedAt.UTC(),
	}

	if r.Parent != nil {
		out.Parent = r.Parent.NameWithOwner
	}

	if r.DefaultBranchRef != nil {
		out.DefaultBranch = r.DefaultBranchRef.Name
	}

	if r.PrimaryLanguage != nil {
		out.Language = r.PrimaryLanguage.Name
		// Unlike a label's color, a language's comes with its "#".
		out.LanguageColor = labelColor(strings.TrimPrefix(r.PrimaryLanguage.Color, "#"))
	}

	return out
}

// graphQLRateLimit is the query's rateLimit object.
type graphQLRateLimit struct {
	Cost      int       `json:"cost"`
	Limit     int       `json:"limit"`
	Remaining int       `json:"remaining"`
	Used      int       `json:"used"`
	ResetAt   time.Time `json:"resetAt"`
}

// graphQLSearch is one aliased search.
type graphQLSearch struct {
	IssueCount int            `json:"issueCount"`
	Nodes      []*graphQLNode `json:"nodes"`
}

// result keeps the pull requests and issues, skipping null and other nodes.
func (s *graphQLSearch) result() SearchResult {
	items := make([]Item, 0, len(s.Nodes))

	for _, n := range s.Nodes {
		if item, ok := n.item(); ok {
			items = append(items, item)
		}
	}

	return SearchResult{IssueCount: s.IssueCount, Items: items}
}

// graphQLNode is one search node: a pull request, an issue, or something else.
type graphQLNode struct {
	TypeName          string             `json:"__typename"`
	ID                string             `json:"id"`
	Number            int                `json:"number"`
	Title             string             `json:"title"`
	URL               string             `json:"url"`
	CreatedAt         time.Time          `json:"createdAt"`
	UpdatedAt         time.Time          `json:"updatedAt"`
	IsDraft           bool               `json:"isDraft"`
	HeadRefName       string             `json:"headRefName"`
	PRState           string             `json:"prState"`
	IssueState        string             `json:"issueState"`
	AuthorAssociation string             `json:"authorAssociation"`
	IsCrossRepository bool               `json:"isCrossRepository"`
	Author            *graphQLActor      `json:"author"`
	Repository        *graphQLRepository `json:"repository"`
	HeadRefOID        string             `json:"headRefOid"`
	Opinions          graphQLOpinions    `json:"opinions"`
}

// item converts a pull request or issue node; ok is false for anything else.
func (n *graphQLNode) item() (Item, bool) {
	if n == nil || n.Repository == nil || n.Number <= 0 {
		return Item{}, false
	}

	if n.TypeName != typePullRequest && n.TypeName != typeIssue {
		return Item{}, false
	}

	item := Item{
		IsPR:              n.TypeName == typePullRequest,
		NodeID:            n.ID,
		Number:            n.Number,
		Title:             n.Title,
		URL:               n.URL,
		CreatedAt:         n.CreatedAt.UTC(),
		UpdatedAt:         n.UpdatedAt.UTC(),
		AuthorAssociation: n.AuthorAssociation,
		RepoOwner:         n.Repository.Owner.Login,
		RepoName:          n.Repository.Name,
		Repo:              n.Repository.repository(),
	}

	if item.IsPR {
		item.State = n.PRState
		item.IsDraft = n.IsDraft
		item.HeadRef = n.HeadRefName
		item.IsCrossRepository = n.IsCrossRepository
		item.HeadOID = n.HeadRefOID
		item.Verdict = n.Opinions.verdict()
	} else {
		item.State = n.IssueState
	}

	if n.Author != nil {
		item.AuthorLogin, item.AuthorType = n.Author.Login, n.Author.TypeName
		if n.Author.TypeName == typeBot {
			item.AuthorAvatarURL = n.Author.AvatarURL
		}
	}

	return item, true
}
