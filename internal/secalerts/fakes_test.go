package secalerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// The names the fake GitHub counts its requests by.
const (
	callGraphQL    = "graphql"
	callPages      = "graphql-pages"
	callAdvisories = "advisories"
	callCode       = "code-scanning"
	callSecret     = "secret-scanning"
	callGeneric    = "generic-secrets"
)

// acmeOrg is the fixtures' org.
const acmeOrg = "acme-org"

// stateClosed is a closed alert's state, as security_alerts stores it.
const stateClosed = "closed"

// start is the rig's first moment.
var start = time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC) //nolint:gochecknoglobals // a fixed test time

// name is the repository owner/repo.
func name(owner, repoName string) repo.Name {
	return repo.Name{Owner: owner, Repo: repoName}
}

// exampleRepo is acme-org/example-repo, the fixtures' first repository.
func exampleRepo() repo.Name {
	return name(acmeOrg, "example-repo")
}

// gqlRepo is the fake GitHub's answer about one repository in a Dependabot query: what it
// answers under the repository's alias and under its setting's, and the errors about each,
// whose paths start with the alias they are about, which the fake renames.
type gqlRepo struct {
	data, setting json.RawMessage
	errs          []map[string]any
}

// restAnswer is the fake GitHub's answer to one REST read: a status and a body, with an
// ETag it answers 304 to and other headers. A zero status is 200.
type restAnswer struct {
	status  int
	body    string
	etag    string
	headers map[string]string
}

// restRead is one REST read the fake received.
type restRead struct {
	call, repo, query, ifNoneMatch string
}

// fakeGitHub is a GitHub that answers the security reads from what each test gives it per
// repository, counting every request, keeping every GraphQL query and REST read, and how
// many REST reads were in flight at once at most.
type fakeGitHub struct {
	t     *testing.T
	calls githubtest.Calls

	mu      sync.Mutex
	gql     map[string]gqlRepo
	gqlFail *restAnswer

	// gqlFailAbout is what the fake answers a Dependabot query asking about a repository
	// with, by the repository's key, in place of its answer.
	gqlFailAbout map[string]*restAnswer

	rest    map[string]restAnswer
	queries []string
	reads   []restRead

	// pages are what the fake answers in a page query about each repository's page of open
	// alerts after the first, by the repository's key and the page's cursor: the alerts'
	// connection. A page it doesn't hold is answered null.
	pages map[string]map[string]json.RawMessage

	// advisories are what the fake answers about each advisory in an advisories query, by
	// GHSA ID (an advisory it doesn't hold is known, with no range of its own), asked the
	// GHSA IDs each such query named, and advisoryFail what it answers every one with.
	advisories   map[string]json.RawMessage
	asked        [][]string
	advisoryFail *restAnswer

	// inFlight and most count the REST reads in flight now and at most; arrived hears each
	// read as it arrives, and gate, when set, holds every read until it is closed.
	inFlight atomic.Int32
	most     atomic.Int32
	arrived  chan struct{}
	gate     chan struct{}
}

// restKey keys a REST answer: the call and the repository's key.
func restKey(call string, r repo.Name) string {
	return call + " " + r.Key()
}

// setGQL sets what the fake answers about r in a Dependabot query.
func (f *fakeGitHub) setGQL(r repo.Name, answer gqlRepo) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.gql[r.Key()] = answer
}

// setPage sets what the fake answers about r's page of open alerts from cursor in a page
// query: conn, the alerts' connection.
func (f *fakeGitHub) setPage(r repo.Name, cursor string, conn json.RawMessage) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.pages[r.Key()] == nil {
		f.pages[r.Key()] = map[string]json.RawMessage{}
	}

	f.pages[r.Key()][cursor] = conn
}

// failGQL has every Dependabot query answered with answer, nil to answer again.
func (f *fakeGitHub) failGQL(answer *restAnswer) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.gqlFail = answer
}

// failing records query, a Dependabot query, and returns what the fake answers it with in
// place of its answer (failGQL, failGQLAbout), nil for none.
func (f *fakeGitHub) failing(query string) *restAnswer {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.queries = append(f.queries, query)
	if f.gqlFail != nil {
		return f.gqlFail
	}

	for _, m := range repoAlias.FindAllStringSubmatch(query, -1) {
		var owner, repoName string

		assert.NoError(f.t, json.Unmarshal([]byte(m[3]), &owner))
		assert.NoError(f.t, json.Unmarshal([]byte(m[4]), &repoName))

		if about := f.gqlFailAbout[name(owner, repoName).Key()]; about != nil {
			return about
		}
	}

	return nil
}

// failGQLAbout has every Dependabot query that asks about r answered with answer, nil to
// answer it again.
func (f *fakeGitHub) failGQLAbout(r repo.Name, answer *restAnswer) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if answer == nil {
		delete(f.gqlFailAbout, r.Key())

		return
	}

	f.gqlFailAbout[r.Key()] = answer
}

// setREST sets what the fake answers to call on r.
func (f *fakeGitHub) setREST(call string, r repo.Name, answer restAnswer) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.rest[restKey(call, r)] = answer
}

// setAdvisory sets what the fake answers about the advisory ghsa: its ranges, each a
// package, a range, and the first patched version ("" for none), more than it lists when
// next.
func (f *fakeGitHub) setAdvisory(ghsa string, next bool, ranges ...[3]string) {
	nodes := make([]string, 0, len(ranges))

	for _, r := range ranges {
		patched := "null"
		if r[2] != "" {
			patched = fmt.Sprintf(`{"identifier": %q}`, r[2])
		}

		nodes = append(nodes, fmt.Sprintf(`{"package": {"name": %q}, "vulnerableVersionRange": %q, "firstPatchedVersion": %s}`,
			r[0], r[1], patched))
	}

	f.setAdvisoryRaw(ghsa, json.RawMessage(fmt.Sprintf(`{"vulnerabilities": {"nodes": [%s], "pageInfo": {"hasNextPage": %t}}}`,
		strings.Join(nodes, ","), next)))
}

// setAdvisoryRaw sets the fake's answer about the advisory ghsa to raw.
func (f *fakeGitHub) setAdvisoryRaw(ghsa string, raw json.RawMessage) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.advisories == nil {
		f.advisories = map[string]json.RawMessage{}
	}

	f.advisories[ghsa] = raw
}

// failAdvisories has every advisories query answered with answer, nil to answer again.
func (f *fakeGitHub) failAdvisories(answer *restAnswer) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.advisoryFail = answer
}

// advisoriesAsked returns the GHSA IDs each advisories query named, in order.
func (f *fakeGitHub) advisoriesAsked() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.asked)
}

// sent returns the GraphQL queries and REST reads received, in order.
func (f *fakeGitHub) sent() ([]string, []restRead) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.queries), slices.Clone(f.reads)
}

// readsOf returns the REST reads of call received, in order.
func (f *fakeGitHub) readsOf(call string) []restRead {
	_, reads := f.sent()

	return slices.DeleteFunc(reads, func(r restRead) bool { return r.call != call })
}

// reposOf returns the repositories call was read on, in order.
func (f *fakeGitHub) reposOf(call string) []string {
	reads := f.readsOf(call)
	out := make([]string, 0, len(reads))

	for _, r := range reads {
		out = append(out, r.repo)
	}

	return out
}

// repoAlias matches each repository a Dependabot query asks about under its alias.
var repoAlias = regexp.MustCompile(`\b(r(\d+)): repository\(owner: ("(?:[^"\\]|\\.)*"), name: ("(?:[^"\\]|\\.)*")\)`)

// advisoryAlias matches each advisory an advisories query asks about under its alias.
var advisoryAlias = regexp.MustCompile(`\b(a\d+): securityAdvisory\(ghsaId: ("(?:[^"\\]|\\.)*")\)`)

// serve answers one request.
func (f *fakeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Ratelimit-Limit", "5000")
	w.Header().Set("X-Ratelimit-Remaining", "4900")
	w.Header().Set("X-Ratelimit-Used", "100")
	w.Header().Set("X-Ratelimit-Reset", strconv.FormatInt(start.Add(time.Hour).Unix(), 10))

	if r.URL.Path == "/graphql" {
		w.Header().Set("X-Ratelimit-Resource", "graphql")
		f.serveGraphQL(w, r)

		return
	}

	w.Header().Set("X-Ratelimit-Resource", "core")
	f.serveREST(w, r)
}

// serveGraphQL answers a Dependabot query, each repository it asks about as the test set
// it, or listed with no alert open and alerts on.
func (f *fakeGitHub) serveGraphQL(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	assert.NoError(f.t, err)

	var body struct {
		Query string `json:"query"`
	}

	assert.NoError(f.t, json.Unmarshal(raw, &body))

	if strings.HasPrefix(body.Query, "query SecurityAdvisories ") {
		f.serveAdvisories(w, body.Query)

		return
	}

	if strings.HasPrefix(body.Query, "query SecurityAlertPages ") {
		f.servePages(w, body.Query)

		return
	}

	f.calls.Add(callGraphQL)

	if fail := f.failing(body.Query); fail != nil {
		answer(w, *fail)

		return
	}

	data := map[string]json.RawMessage{"rateLimit": json.RawMessage(`{"cost":1}`)}
	errs := []map[string]any{}

	for _, m := range repoAlias.FindAllStringSubmatch(body.Query, -1) {
		var owner, repoName string

		assert.NoError(f.t, json.Unmarshal([]byte(m[3]), &owner))
		assert.NoError(f.t, json.Unmarshal([]byte(m[4]), &repoName))

		f.mu.Lock()
		a, ok := f.gql[name(owner, repoName).Key()]
		f.mu.Unlock()

		if !ok {
			a = listedRepo(true)
		}

		data[m[1]], data["e"+m[2]] = orNull(a.data), orNull(a.setting)

		for _, e := range a.errs {
			errs = append(errs, renamed(e, m[2]))
		}
	}

	out := map[string]any{"data": data}
	if len(errs) > 0 {
		out["errors"] = errs
	}

	encoded, err := json.Marshal(out)
	assert.NoError(f.t, err)

	answer(w, restAnswer{body: string(encoded)})
}

// pageAlias matches each repository a page query asks about under its alias, with the
// cursor its page starts from.
var pageAlias = regexp.MustCompile(`\b(r\d+): repository\(owner: ("(?:[^"\\]|\\.)*"), name: ("(?:[^"\\]|\\.)*")\) ` +
	`\{ vulnerabilityAlerts\(states: OPEN, first: \d+, after: ("(?:[^"\\]|\\.)*")\)`)

// servePages answers a page query, each repository's page as the test set it (setPage), or
// null.
func (f *fakeGitHub) servePages(w http.ResponseWriter, query string) {
	f.calls.Add(callPages)

	data := map[string]any{"rateLimit": map[string]int{"cost": 1}}

	for _, m := range pageAlias.FindAllStringSubmatch(query, -1) {
		var owner, repoName, cursor string

		assert.NoError(f.t, json.Unmarshal([]byte(m[2]), &owner))
		assert.NoError(f.t, json.Unmarshal([]byte(m[3]), &repoName))
		assert.NoError(f.t, json.Unmarshal([]byte(m[4]), &cursor))

		f.mu.Lock()
		conn, ok := f.pages[name(owner, repoName).Key()][cursor]
		f.mu.Unlock()

		data[m[1]] = nil
		if ok {
			data[m[1]] = map[string]json.RawMessage{"vulnerabilityAlerts": conn}
		}
	}

	encoded, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		f.t.Errorf("encode the pages' answer: %v", err)

		return
	}

	answer(w, restAnswer{body: string(encoded)})
}

// serveAdvisories answers an advisories query, each advisory as the test set it, or known
// with no range of its own.
func (f *fakeGitHub) serveAdvisories(w http.ResponseWriter, query string) {
	f.calls.Add(callAdvisories)

	data := map[string]json.RawMessage{"rateLimit": json.RawMessage(`{"cost":1}`)}
	ids := []string{}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.advisoryFail != nil {
		answer(w, *f.advisoryFail)

		return
	}

	for _, m := range advisoryAlias.FindAllStringSubmatch(query, -1) {
		var ghsa string

		if err := json.Unmarshal([]byte(m[2]), &ghsa); err != nil {
			f.t.Errorf("an advisory's ID isn't a JSON string: %v", err)

			continue
		}

		ids = append(ids, ghsa)

		a, ok := f.advisories[ghsa]
		if !ok {
			a = json.RawMessage(`{"vulnerabilities": {"nodes": [], "pageInfo": {"hasNextPage": false}}}`)
		}

		data[m[1]] = a
	}

	f.asked = append(f.asked, ids)

	encoded, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		f.t.Errorf("encode the advisories' answer: %v", err)

		return
	}

	answer(w, restAnswer{body: string(encoded)})
}

// gqlError is a GraphQL error of typ ("" for none) in GitHub's words, msg, about path.
func gqlError(typ, msg string, path ...any) map[string]any {
	e := map[string]any{"path": path, "message": msg}
	if typ != "" {
		e["type"] = typ
	}

	return e
}

// renamed is e, an error about a repository's alias or its setting's, about index's.
func renamed(e map[string]any, index string) map[string]any {
	out := maps.Clone(e)

	path, _ := e["path"].([]any)
	if len(path) > 0 {
		top, _ := path[0].(string)
		moved := slices.Clone(path)
		moved[0] = top[:1] + index
		out["path"] = moved
	}

	return out
}

// orNull is raw, or JSON's null for none.
func orNull(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage("null")
	}

	return raw
}

// serveREST answers a code or secret scanning read as the test set it, or with none open,
// and 304 to the ETag of the answer it would give.
func (f *fakeGitHub) serveREST(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if !assert.Len(f.t, parts, 5, r.URL.Path) {
		return
	}

	call := parts[3]
	if call == callSecret && r.URL.Query().Get("secret_type") != "" {
		call = callGeneric
	}

	name := name(parts[1], parts[2])

	f.calls.Add(call)

	defer f.inFlight.Add(-1)

	f.noteInFlight(f.inFlight.Add(1))

	a := f.received(restRead{call: call, repo: name.String(), query: r.URL.RawQuery, ifNoneMatch: r.Header.Get("If-None-Match")})

	if a.etag != "" && r.Header.Get("If-None-Match") == a.etag {
		answer(w, restAnswer{status: http.StatusNotModified, etag: a.etag})

		return
	}

	answer(w, a)
}

// noteInFlight records n REST reads in flight at once.
func (f *fakeGitHub) noteInFlight(n int32) {
	for most := f.most.Load(); n > most && !f.most.CompareAndSwap(most, n); most = f.most.Load() {
	}
}

// received records read, tells the test it arrived and holds it while the gate is shut,
// and returns the answer to it: as the test set it, or none open.
func (f *fakeGitHub) received(read restRead) restAnswer {
	f.mu.Lock()
	f.reads = append(f.reads, read)
	a, ok := f.rest[read.call+" "+strings.ToLower(read.repo)]
	arrived, gate := f.arrived, f.gate
	f.mu.Unlock()

	if arrived != nil {
		arrived <- struct{}{}
	}

	if gate != nil {
		<-gate
	}

	if !ok {
		a = restAnswer{body: "[]", etag: `W/"none-` + read.call + `-` + strings.ToLower(read.repo) + `"`}
	}

	return a
}

// answer writes a.
func answer(w http.ResponseWriter, a restAnswer) {
	for k, v := range a.headers {
		w.Header().Set(k, v)
	}

	if a.etag != "" {
		w.Header().Set("ETag", a.etag)
	}

	w.WriteHeader(max(a.status, http.StatusOK))
	_, _ = io.WriteString(w, a.body)
}

// gitHubClient is the GitHub a sweep reads through, over the real client and a token
// source, as core adapts it: a token that can't be lent is ErrSignedOut.
type gitHubClient struct {
	client *github.Client
	tokens github.Tokens
}

func (g gitHubClient) SecurityAlerts(
	ctx context.Context, repos []repo.Name, fixBranches map[string][]string, pulls map[string][]int,
) (map[string]github.RepoAlerts, error) {
	return withToken(ctx, g.tokens, func(tok github.Token) (map[string]github.RepoAlerts, error) {
		return g.client.SecurityAlerts(ctx, tok, repos, fixBranches, pulls)
	})
}

func (g gitHubClient) CodeScanningAlerts(
	ctx context.Context, r repo.Name, etag string,
) (*github.AlertList[github.CodeScanningAlert], error) {
	return withToken(ctx, g.tokens, func(tok github.Token) (*github.AlertList[github.CodeScanningAlert], error) {
		return g.client.CodeScanningAlerts(ctx, tok, r, etag)
	})
}

func (g gitHubClient) SecretScanningAlerts(
	ctx context.Context, r repo.Name, etag string, types ...string,
) (*github.AlertList[github.SecretScanningAlert], error) {
	return withToken(ctx, g.tokens, func(tok github.Token) (*github.AlertList[github.SecretScanningAlert], error) {
		return g.client.SecretScanningAlerts(ctx, tok, r, etag, types...)
	})
}

func (g gitHubClient) AdvisoryRanges(ctx context.Context, ghsas []string) (map[string]github.AdvisoryRanges, error) {
	return withToken(ctx, g.tokens, func(tok github.Token) (map[string]github.AdvisoryRanges, error) {
		return g.client.AdvisoryRanges(ctx, tok, ghsas)
	})
}

// withToken runs call with a token from tokens, as core's adapter does.
func withToken[T any](ctx context.Context, tokens github.Tokens, call func(github.Token) (T, error)) (T, error) {
	got, err := github.WithToken(ctx, tokens, call)
	if errors.Is(err, github.ErrNotLoggedIn) || errors.Is(err, github.ErrGHNotFound) {
		return got, fmt.Errorf("%w: %w", ErrSignedOut, err)
	}

	return got, err
}

// fakeRepos is the clones and the rules a test gives the sweep.
type fakeRepos struct {
	mu     sync.Mutex
	clones Clones
	rules  reporules.Rules
	err    error
}

func (f *fakeRepos) Clones(context.Context) (Clones, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return Clones{Repos: slices.Clone(f.clones.Repos), Complete: f.clones.Complete, Dirs: maps.Clone(f.clones.Dirs)}, f.err
}

func (f *fakeRepos) RepoRules(context.Context) (reporules.Rules, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.rules, nil
}

// set sets the clones, listed whole, and the rules.
func (f *fakeRepos) set(clones []repo.Name, rules reporules.Rules) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.clones, f.rules = Clones{Repos: clones, Complete: true}, rules
}

// fakeSettings is the Security tab's settings a test gives the service.
type fakeSettings struct {
	mu  sync.Mutex
	cfg securityprefs.Config
	err error
}

func (f *fakeSettings) Security(context.Context) (securityprefs.Config, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.cfg, f.err
}

// fail has every read fail with err from now on, or read again for nil.
func (f *fakeSettings) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.err = err
}

// change changes the settings with fn.
func (f *fakeSettings) change(fn func(*securityprefs.Config)) {
	f.mu.Lock()
	defer f.mu.Unlock()

	fn(&f.cfg)
}

// fakeBudget holds the REST reads while held.
type fakeBudget struct {
	mu    sync.Mutex
	until time.Time
}

func (f *fakeBudget) RESTHeld(context.Context) (time.Time, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.until, !f.until.IsZero()
}

// hold holds the REST reads until until, or lets them go for the zero time.
func (f *fakeBudget) hold(until time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.until = until
}

// fakeItems is the inbox's pull requests a test gives the service.
type fakeItems struct {
	mu    sync.Mutex
	pulls []InboxPull
	err   error
}

func (f *fakeItems) Pulls(context.Context) ([]InboxPull, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.pulls), f.err
}

// set sets the inbox's pull requests.
func (f *fakeItems) set(pulls ...InboxPull) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.pulls = pulls
}

// fakeSessions is the agent sessions running a test gives the service, and what each said
// last, by its ID: whole, unless partial names it, and an error for one wordsErr names.
type fakeSessions struct {
	mu       sync.Mutex
	live     []AgentSession
	err      error
	words    map[string]string
	partial  map[string]bool
	wordsErr map[string]error
	asked    []string
}

func (f *fakeSessions) List(context.Context) ([]AgentSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.live), f.err
}

func (f *fakeSessions) LastWords(_ context.Context, id string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.asked = append(f.asked, id)

	return f.words[id], f.partial[id], f.wordsErr[id]
}

// set sets the sessions running.
func (f *fakeSessions) set(live ...AgentSession) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.live = live
}

// fakeRoutines is what Autopilot does on items, as a test gives it, and the items it was
// asked about.
type fakeRoutines struct {
	mu    sync.Mutex
	on    map[int64]RoutineOn
	asked [][]int64
}

func (f *fakeRoutines) OnItems(_ context.Context, ids []int64) (map[int64]RoutineOn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.asked = append(f.asked, slices.Clone(ids))
	out := map[int64]RoutineOn{}

	for _, id := range ids {
		if r, ok := f.on[id]; ok {
			out[id] = r
		}
	}

	return out, nil
}

// fakeNotices records what the service told.
type fakeNotices struct {
	mu   sync.Mutex
	told []Notice
}

func (f *fakeNotices) Notice(_ context.Context, n Notice) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.told = append(f.told, n)
}

// take returns what was told since the last take.
func (f *fakeNotices) take() []Notice {
	f.mu.Lock()
	defer f.mu.Unlock()

	out := f.told
	f.told = nil

	return out
}

// fakeManifests is the clones' Go requirements a test gives the service, counting the
// reads.
type fakeManifests struct {
	mu    sync.Mutex
	read  GoClones
	err   error
	reads int
}

func (f *fakeManifests) GoClones(context.Context) (GoClones, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.reads++

	return GoClones{Clones: slices.Clone(f.read.Clones), ReadAt: f.read.ReadAt}, f.err
}

// set sets the clones read, at.
func (f *fakeManifests) set(at time.Time, clones ...GoClone) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.read = GoClones{Clones: clones, ReadAt: at}
}

// fail has every read fail with err from now on, or read again for nil.
func (f *fakeManifests) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.err = err
}

// readCount returns how many reads there were.
func (f *fakeManifests) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.reads
}

// defaultOID is the default branch's newest commit every listed Dependabot answer of the
// fake GitHub's names (listedWith).
const defaultOID = "abc"

// goClone is r's clone, read at origin/main at the commit GitHub has (defaultOID), holding
// one go.mod at its root, read whole, with requires.
func goClone(r repo.Name, requires ...GoRequirement) GoClone {
	return GoClone{
		Repo: r, Tip: "origin/main", Commit: defaultOID, Modules: []GoModule{{Path: "go.mod", Read: true, Requires: requires}},
	}
}

// rig is a Service over a fresh database and the fakes, with the switch on.
type rig struct {
	svc       *Service
	gitHub    GitHub
	gh        *fakeGitHub
	repos     *fakeRepos
	settings  *fakeSettings
	budget    *fakeBudget
	items     *fakeItems
	live      *fakeSessions
	routines  *fakeRoutines
	notices   *fakeNotices
	manifests *fakeManifests
	inbox     *fakeInbox
	tokens    *githubtest.Tokens
	clock     *testutil.Clock
	loc       *time.Location
	events    *testutil.Events
	progress  *testutil.Events
	logs      *testutil.Logs
}

// newRig returns a rig that reads clones, the switch on.
func newRig(t *testing.T, clones ...repo.Name) *rig {
	t.Helper()

	gh := &fakeGitHub{
		t: t, gql: map[string]gqlRepo{}, rest: map[string]restAnswer{}, pages: map[string]map[string]json.RawMessage{},
		gqlFailAbout: map[string]*restAnswer{},
	}
	srv := httptest.NewServer(http.HandlerFunc(gh.serve))
	t.Cleanup(srv.Close)

	r := &rig{
		gh: gh, repos: &fakeRepos{}, settings: &fakeSettings{cfg: securityprefs.Defaults()}, budget: &fakeBudget{},
		items: &fakeItems{}, live: &fakeSessions{}, routines: &fakeRoutines{on: map[int64]RoutineOn{}},
		notices: &fakeNotices{}, inbox: &fakeInbox{}, tokens: githubtest.NewTokens(), clock: testutil.NewClock(start), loc: time.UTC,
		events: &testutil.Events{}, progress: &testutil.Events{}, logs: &testutil.Logs{},
	}
	r.settings.cfg.Enabled = true
	r.repos.set(clones, reporules.Rules{Pinned: []string{}, Muted: []string{}})

	client := &github.Client{BaseURL: srv.URL, HTTP: srv.Client(), UserAgent: "test-agent/0.0.1"}

	r.gitHub = gitHubClient{client: client, tokens: r.tokens}
	r.svc = r.serviceOver(testutil.DB(t))
	byFix(t, r.svc)

	return r
}

// byFix keeps the fix lens on s, as the tests of the cards by fix read them: a test of the
// repository lens asks for it (SetLens).
func byFix(t testing.TB, s *Service) {
	t.Helper()

	require.NoError(t, s.prefs.Set(t.Context(), KeyLens, string(LensFix)))
}

// serviceOver is a Service over pool and the rig's fakes, the clones' Go requirements read
// once the rig has them (withManifests).
func (r *rig) serviceOver(pool *sql.DB) *Service {
	return r.serviceTelling(pool, progressApart{rest: r.events, progress: r.progress})
}

// serviceTelling is serviceOver's Service, telling events.
func (r *rig) serviceTelling(pool *sql.DB, events event.Sink) *Service {
	var manifests Manifests
	if r.manifests != nil {
		manifests = r.manifests
	}

	return NewService(Config{
		Pool: pool, GitHub: r.gitHub, Repos: r.repos, Settings: r.settings, Budget: r.budget, Items: r.items,
		Sessions: r.live, Routines: r.routines, Notices: r.notices, Manifests: manifests, Inbox: r.inbox, Clock: r.clock,
		Location: r.loc, Events: events, Logger: r.logs.Logger(),
	})
}

// withManifests has the rig's Service read the clones' Go requirements from a fake that
// holds clones, read at the rig's start, and returns the fake.
func (r *rig) withManifests(clones ...GoClone) *fakeManifests {
	r.manifests = &fakeManifests{}
	r.manifests.set(start, clones...)
	r.svc = r.serviceOver(r.svc.db)

	return r.manifests
}

// restart has the rig's Service start again over the same database, holding nothing in
// memory, as the app does after a quit.
func (r *rig) restart() {
	r.svc = r.serviceOver(r.svc.db)
}

// checkNow runs Check now, which must read without error, and returns the status.
func (r *rig) checkNow(t *testing.T) Status {
	t.Helper()

	st, err := r.svc.CheckNow(t.Context())
	require.NoError(t, err)

	return st
}

// sweep runs a timed sweep, which must read everything it meant to.
func (r *rig) sweep(t *testing.T) {
	t.Helper()

	require.NoError(t, r.svc.sweep(t.Context(), false))
}

// cards returns the view, which must read.
func (r *rig) cards(t *testing.T) View {
	t.Helper()

	v, err := r.svc.Cards(t.Context())
	require.NoError(t, err)

	return v
}

// status returns the status, which must read.
func (r *rig) status(t *testing.T) Status {
	t.Helper()

	st, err := r.svc.Status(t.Context())
	require.NoError(t, err)

	return st
}

// capOf returns what the rig's database holds of r's list.
func (rg *rig) capOf(t *testing.T, r repo.Name, l List) capRow {
	t.Helper()

	caps, err := rg.svc.listCaps(t.Context())
	require.NoError(t, err)

	c, ok := caps[capKey{repo: r.Key(), list: l}]
	require.True(t, ok, "%s has a row for %s", r, l)

	return c
}

// alertStates returns the states of every stored alert of kind on r, by number.
func (rg *rig) alertStates(t *testing.T, r repo.Name, kind Kind) map[int64]string {
	t.Helper()

	return testutil.Map[int64, string](t, rg.svc.db,
		`SELECT number, state FROM security_alerts WHERE repo_owner = ? AND repo_name = ? AND kind = ?`,
		r.Owner, r.Repo, string(kind))
}

// listedRepo is a Dependabot answer about a repository listed with no alert open, its
// alerts on or off.
func listedRepo(on bool) gqlRepo {
	return listedWith(on, 0, false)
}

// listedWith is a Dependabot answer about a repository listed with nodes, the alerts on or
// off, GitHub counting total open, more than it lists when next.
func listedWith(on bool, total int, next bool, nodes ...string) gqlRepo {
	return gqlRepo{
		data: json.RawMessage(fmt.Sprintf(`{"isArchived": false, "defaultBranchRef": {"target": {"oid": "abc"}}, `+
			`"vulnerabilityAlerts": {"totalCount": %d, "pageInfo": {"hasNextPage": %t}, "nodes": [%s]}}`,
			max(total, len(nodes)), next, strings.Join(nodes, ","))),
		setting: json.RawMessage(fmt.Sprintf(`{"hasVulnerabilityAlertsEnabled": %t}`, on)),
	}
}

// depAlert is one Dependabot alert's node: number, on advisory ghsa of severity, for
// package pkg, a runtime dependency.
func depAlert(number int, ghsa, severity, pkg string) string {
	return depAlertWith(number, ghsa, severity, pkg, "RUNTIME", "null")
}

// depAlertWith is one Dependabot alert's node as depAlert's, of scope (RUNTIME or
// DEVELOPMENT), with update, its dependabotUpdate's JSON.
func depAlertWith(number int, ghsa, severity, pkg, scope, update string) string {
	return fmt.Sprintf(`{"number": %d, "createdAt": "2026-11-2%dT10:00:00Z", "vulnerableManifestPath": "go.mod",
		"vulnerableRequirements": "= 0.30.0", "dependencyScope": %q,
		"securityAdvisory": {"ghsaId": %q, "summary": "A flaw in %s", "severity": %q,
			"permalink": "https://github.com/advisories/%s", "identifiers": [{"type": "CVE", "value": "CVE-2026-1%04d"}]},
		"securityVulnerability": {"vulnerableVersionRange": "< 0.31.0", "package": {"name": %q, "ecosystem": "GO"},
			"firstPatchedVersion": {"identifier": "0.31.0"}},
		"dependabotUpdate": %s}`, number, number%10, scope, ghsa, pkg, severity, ghsa, number, pkg, update)
}

// dependabotPull is a dependabotUpdate naming Dependabot's pull request number, in state
// (OPEN, CLOSED, or MERGED), merged at mergedAt ("" for null).
func dependabotPull(number int, state, mergedAt string) string {
	merged := "null"
	if mergedAt != "" {
		merged = strconv.Quote(mergedAt)
	}

	return fmt.Sprintf(`{"pullRequest": {"number": %d, "state": %q, "mergedAt": %s, `+
		`"headRefName": "dependabot/go_modules/golang.org/x/net-0.31.0"}, "error": null}`, number, state, merged)
}

// dependabotFailed is a dependabotUpdate saying Dependabot couldn't open a pull request.
func dependabotFailed(title string) string {
	return fmt.Sprintf(`{"pullRequest": null, "error": {"errorType": "security_update_not_possible", "title": %q}}`, title)
}

// withFixPulls is answer with the newest pull request of each fix branch the query asks
// about, in the order fixBranches gives them (f0, f1, ...), each JSON as GitHub answers it.
func withFixPulls(answer gqlRepo, pulls ...string) gqlRepo {
	var data map[string]json.RawMessage
	if err := json.Unmarshal(answer.data, &data); err != nil {
		panic(err)
	}

	for i, p := range pulls {
		data["f"+strconv.Itoa(i)] = json.RawMessage(p)
	}

	encoded, err := json.Marshal(data)
	if err != nil {
		panic(err)
	}

	answer.data = encoded

	return answer
}

// withNumberedPulls is answer with each pull request the query reads by number, in the
// order it asks them (p0, p1, ...), each JSON as GitHub answers it (numberedPull, or null).
func withNumberedPulls(answer gqlRepo, pulls ...string) gqlRepo {
	var data map[string]json.RawMessage
	if err := json.Unmarshal(answer.data, &data); err != nil {
		panic(err)
	}

	for i, p := range pulls {
		data["p"+strconv.Itoa(i)] = json.RawMessage(p)
	}

	encoded, err := json.Marshal(data)
	if err != nil {
		panic(err)
	}

	answer.data = encoded

	return answer
}

// numberedPull is a pull request read by its number: number, in state, merged at mergedAt
// ("" for null), its checks' overall state checks ("" for none).
func numberedPull(number int, state, mergedAt, checks string) string {
	merged, rollup := "null", "null"
	if mergedAt != "" {
		merged = strconv.Quote(mergedAt)
	}

	if checks != "" {
		rollup = fmt.Sprintf(`{"state": %q}`, checks)
	}

	return fmt.Sprintf(`{"number": %d, "state": %q, "mergedAt": %s, `+
		`"headRefName": "dependabot/go_modules/golang.org/x/net-0.31.0", "statusCheckRollup": %s}`,
		number, state, merged, rollup)
}

// fixPullAnswer is a fix branch's answer: its newest pull request, number, in state, merged
// at mergedAt ("" for null).
func fixPullAnswer(number int, state, mergedAt string) string {
	merged := "null"
	if mergedAt != "" {
		merged = strconv.Quote(mergedAt)
	}

	return fmt.Sprintf(`{"nodes": [{"number": %d, "state": %q, "mergedAt": %s, "isCrossRepository": false}]}`,
		number, state, merged)
}

// fixSeed is a fix a test seeds, as phase 6's launches will record one.
type fixSeed struct {
	kind        Kind
	group       string
	repo        repo.Name
	alertNumber int
	branch      string
	worktree    string
	prNumber    int
	prState     PullState
	mergedAt    *time.Time
}

// seedFix stores f, launched now, and returns its id.
func (rg *rig) seedFix(t *testing.T, f fixSeed) int64 {
	t.Helper()

	res, err := rg.svc.db.ExecContext(t.Context(), `INSERT INTO security_fixes (kind, group_key, repo_owner, repo_name,
		alert_number, task_branch, worktree, launched_at, pr_number, pr_state, merged_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(f.kind), f.group, f.repo.Owner, f.repo.Repo, f.alertNumber, f.branch, f.worktree, rg.clock.Now().UTC(),
		f.prNumber, string(f.prState), f.mergedAt)
	require.NoError(t, err)

	id, err := res.LastInsertId()
	require.NoError(t, err)

	return id
}

// fixClosedAt returns when the fix with id was resolved, nil while it isn't.
func (rg *rig) fixClosedAt(t *testing.T, id int64) *time.Time {
	t.Helper()

	var closed *time.Time

	require.NoError(t, rg.svc.db.QueryRowContext(t.Context(),
		`SELECT closed_at FROM security_fixes WHERE id = ?`, id).Scan(&closed))

	return closed
}

// rowOf returns the row of r on the open card key, which must be there.
func rowOf(t *testing.T, v View, key string, r repo.Name) Row {
	t.Helper()

	for _, c := range v.Open {
		if c.Key != key {
			continue
		}

		for _, row := range c.Rows {
			if row.Owner == r.Owner && row.Name == r.Repo {
				return row
			}
		}
	}

	require.Failf(t, "no row", "%s has no open row on %s", r, key)

	return Row{}
}

// fixtureGQL loads githubtest.SecurityAlertsAnswer into the fake, each of its repositories
// answered as the fixture answers it, and octo-user/busy-repo's next page as
// githubtest.SecurityAlertPagesAnswer answers it.
func (f *fakeGitHub) fixtureGQL(t *testing.T) {
	t.Helper()

	var fixture struct {
		Data   map[string]json.RawMessage `json:"data"`
		Errors []map[string]any           `json:"errors"`
	}

	require.NoError(t, json.Unmarshal(githubtest.SecurityAlertsAnswer(), &fixture))

	for i, r := range githubtest.SecurityRepos() {
		index := strconv.Itoa(i)
		a := gqlRepo{data: fixture.Data["r"+index], setting: fixture.Data["e"+index]}

		for _, e := range fixture.Errors {
			path, _ := e["path"].([]any)
			if top, _ := path[0].(string); top == "r"+index || top == "e"+index {
				a.errs = append(a.errs, e)
			}
		}

		f.setGQL(r, a)
	}

	var pages struct {
		Data struct {
			R0 struct {
				VulnerabilityAlerts json.RawMessage `json:"vulnerabilityAlerts"`
			} `json:"r0"`
		} `json:"data"`
	}

	require.NoError(t, json.Unmarshal(githubtest.SecurityAlertPagesAnswer(), &pages))
	f.setPage(name("octo-user", "busy-repo"), githubtest.BusyAlertsCursor, pages.Data.R0.VulnerabilityAlerts)
}

// codeAlert is one code scanning alert, as GitHub's REST list holds it: number, of CodeQL's
// rule, of security severity (null for "").
func codeAlert(number int, rule, severity string) string {
	sev := "null"
	if severity != "" {
		sev = strconv.Quote(severity)
	}

	return fmt.Sprintf(`{"number": %d, "created_at": "2026-11-26T07:45:12Z", "updated_at": "2026-11-26T07:45:12Z",
		"html_url": "https://github.com/acme-org/example-repo/security/code-scanning/%d", "state": "open",
		"rule": {"id": %q, "name": %q, "severity": "warning", "description": "A rule", "security_severity_level": %s},
		"tool": {"name": "CodeQL"}, "most_recent_instance": {"ref": "refs/heads/main", "commit_sha": "abc",
		"message": {"text": "Found it."}, "location": {"path": "main.go", "start_line": 3, "end_line": 3}}}`,
		number, number, rule, rule, sev)
}

// secretAlert is one secret scanning alert of typ, as GitHub's REST list holds it, without
// the secret.
func secretAlert(number int, typ string) string {
	return fmt.Sprintf(`{"number": %d, "created_at": "2026-11-26T11:20:00Z", "updated_at": "2026-11-26T11:20:00Z",
		"html_url": "https://github.com/acme-org/example-repo/security/secret-scanning/%d", "state": "open",
		"secret_type": %q, "secret_type_display_name": %q, "validity": "unknown",
		"first_location_detected": {"path": "config.yml", "start_line": 1, "end_line": 1, "commit_sha": "abc"}}`,
		number, number, typ, typ)
}

// list is a REST list of alerts, with etag.
func list(etag string, alerts ...string) restAnswer {
	return restAnswer{body: "[" + strings.Join(alerts, ",") + "]", etag: etag}
}

// fakeInbox is the inbox a test hands the related pull requests it doesn't hold, recording
// each call's.
type fakeInbox struct {
	mu    sync.Mutex
	reads [][]PullRef
}

func (f *fakeInbox) ReadPulls(_ context.Context, pulls []PullRef) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.reads = append(f.reads, slices.Clone(pulls))

	return nil
}

// calls returns the pull requests each call was handed, in order.
func (f *fakeInbox) calls() [][]PullRef {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.reads)
}

// progressApart is an event sink that keeps the sweeps' progress apart from the rest, so a
// test counts what the window is told of the tab apart from how far a sweep got.
type progressApart struct {
	rest, progress *testutil.Events
}

func (p progressApart) Emit(e event.Event) {
	if _, ok := e.(event.SecurityProgress); ok {
		p.progress.Emit(e)

		return
	}

	p.rest.Emit(e)
}
