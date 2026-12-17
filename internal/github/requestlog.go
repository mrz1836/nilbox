package github

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"
)

const (
	// requestIDHeader carries the ID GitHub gives each request it answers, by which its
	// support can find a failure of its own, such as a 500.
	requestIDHeader = "X-GitHub-Request-Id"

	// maxAnswerStart caps how many bytes of an answer answerStart reads: enough for
	// maxMessageRunes runes of any size.
	maxAnswerStart = 4 * maxMessageRunes
)

// loggedRequest is what the log says of one request do sent: its method and path, the
// GraphQL request's name ("" for a REST call), whether it changes something on GitHub (a
// REST call other than a GET, or a GraphQL mutation), and when it was sent.
type loggedRequest struct {
	method, path, name string
	write              bool
	start              time.Time
}

// newLoggedRequest is the request do sends now with method to path, given its options.
func newLoggedRequest(method, path string, o requestOptions) loggedRequest {
	write := o.mutation || (method != http.MethodGet && path != graphQLPath)

	return loggedRequest{method: method, path: path, name: o.name, write: write, start: time.Now()}
}

// attrs are the request's own fields of a record: its method, path, name, purpose
// (WithPurpose), whether it writes, and how long it has taken so far.
func (r loggedRequest) attrs(ctx context.Context) []any {
	out := []any{"method", r.method, "path", r.path}

	if r.name != "" {
		out = append(out, "query", r.name)
	}

	if p := PurposeOf(ctx); p != PurposeOther {
		out = append(out, "purpose", string(p))
	}

	if r.write {
		out = append(out, "write", true)
	}

	return append(out, "took_ms", time.Since(r.start).Milliseconds())
}

// logNoAnswer logs r, which got no answer from GitHub (err): at Warn, but at Debug when the
// caller gave up, or the client is offline, which says so itself.
func (c *Client) logNoAnswer(ctx context.Context, r loggedRequest, err error) {
	level := slog.LevelWarn
	if ctx.Err() != nil || errors.Is(err, ErrOffline) {
		level = slog.LevelDebug
	}

	c.log(ctx, level, "a GitHub request got no answer", append(r.attrs(ctx), "error", err))
}

// logUnread logs r, whose answer resp could not be read (err), at Warn, or at Debug when
// the caller gave up.
func (c *Client) logUnread(ctx context.Context, r loggedRequest, resp *http.Response, err error) {
	level := slog.LevelWarn
	if ctx.Err() != nil {
		level = slog.LevelDebug
	}

	attrs := append(r.attrs(ctx), "status", resp.StatusCode, "request_id", resp.Header.Get(requestIDHeader), "error", err)
	c.log(ctx, level, "could not read GitHub's answer to a request", attrs)
}

// logAnswer logs GitHub's answer to r, resp, whose body is data: at Debug, with its status
// and GitHub's ID for the request, and, when GitHub refused or failed it (failed), at
// failureLevel, with GitHub's message, or the start of an answer that carries none, and how
// long GitHub asked the app to wait.
func (c *Client) logAnswer(ctx context.Context, r loggedRequest, resp *http.Response, data []byte, failed *StatusError) {
	level, msg := slog.LevelDebug, "GitHub answered a request"
	if failed != nil {
		level, msg = failureLevel(r, failed), "GitHub refused or failed a request"
	}

	if c.Logger == nil || !c.Logger.Enabled(ctx, level) {
		return
	}

	attrs := append(r.attrs(ctx), "status", resp.StatusCode, "request_id", resp.Header.Get(requestIDHeader))

	if failed != nil {
		switch {
		case failed.Message != "":
			attrs = append(attrs, "message", failed.Message)
		case len(data) > 0:
			attrs = append(attrs, "answer", answerStart(data))
		}

		if failed.RetryAfter > 0 {
			attrs = append(attrs, "retry_after", failed.RetryAfter.String())
		}
	}

	c.log(ctx, level, msg, attrs)
}

// logGraphQLErrors logs the errors GitHub's answer to the GraphQL request name carried,
// with GitHub's ID for the request from header: at Warn when they failed a mutation (fatal),
// else at Debug, since a query's caller says what its failure stopped.
func (c *Client) logGraphQLErrors(
	ctx context.Context, name string, mutation, fatal bool, header http.Header, errs []graphQLError,
) {
	level := slog.LevelDebug
	if fatal && mutation {
		level = slog.LevelWarn
	}

	attrs := []any{
		"query", name, "write", mutation, "fatal", fatal, "request_id", header.Get(requestIDHeader),
		"errors", graphQLErr(errs).Error(),
	}

	if p := PurposeOf(ctx); p != PurposeOther {
		attrs = append(attrs, "purpose", string(p))
	}

	c.log(ctx, level, "GitHub's answer to a GraphQL request carried errors", attrs)
}

// logUndecoded logs the answer to the GraphQL request name that could not be decoded
// (err), with GitHub's ID for the request from header and the answer's size: at Warn for a
// mutation, which GitHub may have made all the same, else at Debug.
func (c *Client) logUndecoded(ctx context.Context, name string, mutation bool, header http.Header, size int, err error) {
	level := slog.LevelDebug
	if mutation {
		level = slog.LevelWarn
	}

	c.log(ctx, level, "could not decode GitHub's answer to a GraphQL request", []any{
		"query", name, "write", mutation, "request_id", header.Get(requestIDHeader), "bytes", size, "error", err,
	})
}

// log writes one record at level when the client has a logger that keeps it.
func (c *Client) log(ctx context.Context, level slog.Level, msg string, attrs []any) {
	if c.Logger == nil || !c.Logger.Enabled(ctx, level) {
		return
	}

	c.Logger.Log(ctx, level, msg, attrs...)
}

// failureLevel is the level a failed answer to r is logged at: Warn for a write, which the
// user asked for, for GitHub's own failure (5xx), and for a rate limit; Debug for a read
// GitHub refused, which its caller handles and says what it stopped, and many of which,
// such as a 404 for something not there, are expected.
func failureLevel(r loggedRequest, failed *StatusError) slog.Level {
	if r.write || failed.StatusCode >= http.StatusInternalServerError || rateLimited(failed) {
		return slog.LevelWarn
	}

	return slog.LevelDebug
}

// answerStart is the start of an answer that carries no message GitHub's way, such as an
// HTML error page or plain text, on one line, its runs of space and control characters
// each made one space, cut at maxMessageRunes.
func answerStart(data []byte) string {
	if len(data) > maxAnswerStart {
		data = data[:maxAnswerStart]
	}

	fields := strings.FieldsFunc(string(data), func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	})

	return truncate(strings.Join(fields, " "))
}
