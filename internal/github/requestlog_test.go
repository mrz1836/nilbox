package github

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/testutil"
)

// testRequestID is the ID the log tests' server gives every request.
const testRequestID = "C0DE:1F2E:3D4C:5B6A"

// loggedClient returns a client pointed at a local server that answers every request
// with status and body and testRequestID, and the logs its Logger writes, Debug and up.
func loggedClient(t *testing.T, status int, body string) (*Client, *testutil.Logs) {
	t.Helper()

	logs := &testutil.Logs{}

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)

		w.Header().Set(requestIDHeader, testRequestID)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	client.Logger = logs.Logger()

	return client, logs
}

func TestAWriteGitHubFailedIsLoggedAsAWarningWithItsRequestID(t *testing.T) {
	t.Parallel()

	client, logs := loggedClient(t, http.StatusInternalServerError, "<html>\n  <body>Server\tError</body>\n</html>\n")

	_, err := client.SubmitReview(WithPurpose(t.Context(), PurposeFixes), NewToken(fakeToken), editRef(),
		ReviewInput{Event: ReviewComment, Body: "Thanks!", CommitID: headSHA})
	require.Error(t, err)

	got := logs.String()
	assert.Contains(t, got, `level=WARN msg="GitHub refused or failed a request" method=POST `+
		`path=/repos/acme-org/example-repo/pulls/42/reviews purpose=fixes write=true took_ms=`)
	assert.Contains(t, got, `status=500 request_id=`+testRequestID+` answer="<html> <body>Server Error</body> </html>"`)
	assert.NotContains(t, got, fakeToken, "the token is never logged")
	assert.NotContains(t, got, "Thanks!", "nor what the request sent")
}

func TestAFailureCarriesGitHubsMessageOverItsAnswer(t *testing.T) {
	t.Parallel()

	client, logs := loggedClient(t, http.StatusUnprocessableEntity,
		`{"message":"Validation Failed","errors":["Can not approve your own pull request"]}`)

	_, _, err := client.do(t.Context(), NewToken(fakeToken), http.MethodPost, "/repos/acme-org/example-repo/pulls/42/reviews", []byte(`{}`))
	require.Error(t, err)

	got := logs.String()
	assert.Contains(t, got, `level=WARN`, "a write")
	assert.Contains(t, got, `status=422 request_id=`+testRequestID+` message="Validation Failed: Can not approve your own pull request"`)
	assert.NotContains(t, got, "answer=")
}

func TestARefusedReadIsLoggedAtDebugAndGitHubsFailureAtWarn(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		want   string
	}{
		{name: "nothing there", status: http.StatusNotFound, want: "level=DEBUG"},
		{name: "forbidden", status: http.StatusForbidden, want: "level=DEBUG"},
		{name: "too many requests", status: http.StatusTooManyRequests, want: "level=WARN"},
		{name: "bad gateway", status: http.StatusBadGateway, want: "level=WARN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			client, logs := loggedClient(t, tc.status, `{"message":"no"}`)

			_, _, err := client.do(t.Context(), NewToken(fakeToken), http.MethodGet, "/repos/acme-org/example-repo", nil)
			require.Error(t, err)

			assert.Contains(t, logs.String(), tc.want+` msg="GitHub refused or failed a request" method=GET path=/repos/acme-org/example-repo took_ms=`)
			assert.NotContains(t, logs.String(), "write=")
		})
	}
}

func TestEveryAnswerIsLoggedAtDebugOnly(t *testing.T) {
	t.Parallel()

	client, logs := loggedClient(t, http.StatusOK, `{"id":1}`)

	_, _, err := client.do(WithPurpose(t.Context(), PurposeInbox), NewToken(fakeToken), http.MethodGet, "/user", nil)
	require.NoError(t, err)

	assert.Contains(t, logs.String(), `level=DEBUG msg="GitHub answered a request" method=GET path=/user purpose=inbox took_ms=`)
	assert.Contains(t, logs.String(), `status=200 request_id=`+testRequestID)

	quiet := &testutil.Logs{}
	client.Logger = slog.New(slog.NewTextHandler(quiet, &slog.HandlerOptions{Level: slog.LevelInfo}))

	_, _, err = client.do(t.Context(), NewToken(fakeToken), http.MethodGet, "/user", nil)
	require.NoError(t, err)
	assert.Empty(t, quiet.String(), "a logger that keeps Info and up hears nothing of an answer that went well")
}

func TestARequestWithNoAnswerIsLogged(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()

	logs := &testutil.Logs{}
	client := &Client{BaseURL: srv.URL, HTTP: srv.Client(), UserAgent: testUserAgent, Logger: logs.Logger()}

	_, _, err := client.do(t.Context(), NewToken(fakeToken), http.MethodGet, "/user", nil)
	require.Error(t, err)
	assert.Contains(t, logs.String(), `level=WARN msg="a GitHub request got no answer" method=GET path=/user took_ms=`)

	canceled, cancel := context.WithCancel(t.Context())
	cancel()

	gaveUp := &testutil.Logs{}
	client.Logger = gaveUp.Logger()

	_, _, err = client.do(canceled, NewToken(fakeToken), http.MethodGet, "/user", nil)
	require.Error(t, err)
	assert.Contains(t, gaveUp.String(), `level=DEBUG msg="a GitHub request got no answer"`, "the caller gave up")
}

func TestAGraphQLAnswersErrorsAreLoggedWithTheRequestsName(t *testing.T) {
	t.Parallel()

	const failed = `{"errors":[{"type":"UNPROCESSABLE","message":"Pull request is in draft state"}]}`

	client, logs := loggedClient(t, http.StatusOK, failed)

	_, err := client.EnableAutoMerge(t.Context(), NewToken(fakeToken), editRef(), "PR_x", MergeMethodSquash, headSHA)
	require.Error(t, err)

	got := logs.String()
	assert.Contains(t, got, `level=DEBUG msg="GitHub answered a request" method=POST path=/graphql query=`)
	assert.Contains(t, got, `level=WARN msg="GitHub's answer to a GraphQL request carried errors" query=`)
	assert.Contains(t, got, `write=true fatal=true request_id=`+testRequestID+` errors="the GitHub GraphQL API returned errors: Pull request is in draft state"`)

	client, logs = loggedClient(t, http.StatusOK, failed)

	_, _, err = postGraphQL[struct{}](t.Context(), client, NewToken(fakeToken), "probe", graphQLRequest{Query: "query { viewer { login } }"}, anyError)
	require.Error(t, err)
	assert.Contains(t, logs.String(), `level=DEBUG msg="GitHub's answer to a GraphQL request carried errors" query=probe write=false fatal=true`,
		"a query's caller says what its failure stopped")

	client, logs = loggedClient(t, http.StatusOK, `{"data":{"viewer":{`)

	_, _, err = postGraphQL[struct{}](t.Context(), client, NewToken(fakeToken), "probe", graphQLRequest{Query: "query { viewer { login } }"}, anyError)
	require.Error(t, err)
	assert.Contains(t, logs.String(), `level=DEBUG msg="could not decode GitHub's answer to a GraphQL request" query=probe write=false`)
}

func TestFailureLevel(t *testing.T) {
	t.Parallel()

	read := loggedRequest{method: http.MethodGet, path: "/user"}
	query := loggedRequest{method: http.MethodPost, path: graphQLPath}
	write := newLoggedRequest(http.MethodDelete, "/notifications/threads/1", requestOptions{})
	mutation := newLoggedRequest(http.MethodPost, graphQLPath, requestOptions{name: "merge", mutation: true})

	assert.True(t, write.write)
	assert.True(t, mutation.write)
	assert.False(t, newLoggedRequest(http.MethodPost, graphQLPath, requestOptions{name: "inbox"}).write, "a GraphQL query reads")

	assert.Equal(t, slog.LevelDebug, failureLevel(read, &StatusError{StatusCode: http.StatusNotFound}))
	assert.Equal(t, slog.LevelDebug, failureLevel(query, &StatusError{StatusCode: http.StatusBadRequest}))
	assert.Equal(t, slog.LevelWarn, failureLevel(read, &StatusError{StatusCode: http.StatusServiceUnavailable}))
	assert.Equal(t, slog.LevelWarn, failureLevel(read, &StatusError{StatusCode: http.StatusForbidden, Message: "API rate limit exceeded"}))
	assert.Equal(t, slog.LevelWarn, failureLevel(write, &StatusError{StatusCode: http.StatusNotFound}))
	assert.Equal(t, slog.LevelWarn, failureLevel(mutation, &StatusError{StatusCode: http.StatusBadRequest}))
}

func TestAnswerStart(t *testing.T) {
	t.Parallel()

	assert.Empty(t, answerStart(nil))
	assert.Equal(t, "a b c", answerStart([]byte("  a\n\tb \x00 c\r\n")))

	long := answerStart([]byte(strings.Repeat("x", 10*maxAnswerStart)))
	assert.LessOrEqual(t, utf8.RuneCountInString(long), maxMessageRunes+1, "cut, its ellipsis aside")
}
