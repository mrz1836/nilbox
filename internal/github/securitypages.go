package github

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The Dependabot read's pages after the first. A repository whose first page GitHub cut
// (pageInfo.hasNextPage) with a cursor has its next page read in a page query, each
// repository under securityRepoPrefix and its index, as in r0, beside up to securityBatch
// others, a connection each, so a query of them costs a point. The pages are read a round
// at a time, every repository still cut asked for its next page in each round, until none
// has one or each has had securityPagesMax pages read, its first included; one still cut
// then stays Truncated. Every page query is counted for PurposeSecurityDependabot, as the
// first query is.

// securityPageField is what a page query asks of one repository, with its field
// (repoField), the page's size, its cursor written by graphQLString, and
// securityAlertsSelection in place of its verbs: the page of its open alerts that starts
// there, asked as the first page is.
const securityPageField = "  %s { vulnerabilityAlerts(states: OPEN, first: %d, after: %s) {\n    %s\n  } }\n"

// alertPageAsk is one repository a page query asks about, from where its next page starts.
type alertPageAsk struct {
	repo   repo.Name
	cursor string
}

// alertPage is one page after the first of a repository's open alerts, as a page query read
// it.
type alertPage struct {
	// listed reports a page GitHub answered with its alerts. One it didn't, as a query that
	// failed or a repository it answered null, tells nothing of the alerts.
	listed bool

	// problem is why the page wasn't listed, or GitHub's words for an error under it, ""
	// when there were none.
	problem string

	// inPart reports a listed page GitHub left part of unanswered: an error under it, or an
	// alert it left null or without an advisory, which is never kept.
	inPart bool

	// total is how many open alerts GitHub counts as it answered the page, alerts those on
	// it, and cursor where the page after it starts, "" for none; more reports GitHub has
	// a page after it, which a page with no cursor can't be followed to.
	total  int
	alerts []DependabotAlert
	cursor string
	more   bool
}

// readAlertPages reads, into answers, the pages after the first of every repository GitHub
// cut with a cursor, a round at a time, at most securityBatch repositories a query and
// securityParallel queries in flight, each query halved when GitHub gives up on it as too
// slow. A page query that fails for a reason not about one repository leaves each of its
// repositories Partial, with no more of its pages read; only ctx ending fails the read.
func (c *Client) readAlertPages(ctx context.Context, tok Token, answers map[string]securityAnswer) error {
	for read := 1; read < securityPagesMax; read++ {
		asks := pageAsks(answers)
		if len(asks) == 0 {
			return nil
		}

		pages, err := c.readPageRound(ctx, tok, asks)
		if err != nil {
			return err
		}

		for key, page := range pages {
			answers[key] = withPage(answers[key], page)
		}
	}

	return nil
}

// readPageRound reads the next page of each repository of asks, as readAlertPages says,
// and returns them by repository key.
func (c *Client) readPageRound(ctx context.Context, tok Token, asks []alertPageAsk) (map[string]alertPage, error) {
	return fanOut(ctx, slices.Collect(slices.Chunk(asks, securityBatch)), securityParallel,
		func(ctx context.Context, batch []alertPageAsk) (map[string]alertPage, error) {
			got, err := sendHalving(ctx, batch, func(ctx context.Context, asks []alertPageAsk) (map[string]alertPage, error) {
				return c.fetchAlertPages(ctx, tok, asks)
			})
			if err == nil || ctx.Err() != nil {
				return got, err
			}

			return failedPages(batch, Redact(err, tok)), nil
		})
}

// pageAsks are the repositories of answers whose next page is to be read, from its cursor,
// in order of their keys.
func pageAsks(answers map[string]securityAnswer) []alertPageAsk {
	var out []alertPageAsk

	for _, key := range slices.Sorted(maps.Keys(answers)) {
		if a := answers[key]; a.cursor != "" {
			out = append(out, alertPageAsk{repo: a.alerts.Repo, cursor: a.cursor})
		}
	}

	return out
}

// failedPages answers each repository of asks, whose page query failed with err: a page
// not listed, in err's words.
func failedPages(asks []alertPageAsk, err error) map[string]alertPage {
	out := make(map[string]alertPage, len(asks))

	for _, ask := range asks {
		out[ask.repo.Key()] = alertPage{problem: uierr.Message(err)}
	}

	return out
}

// withPage is a, a repository's answer, with page, its next page, read into it: the page's
// alerts after a's, each alert once, and the cursor of the page after it. The answer stays
// Truncated while GitHub has a next page, and turns Partial, so no caller takes an alert
// missing from it for one closed, when the page wasn't listed, was answered in part, came
// with a count other than the first page's (a cursor can shift past an alert still open as
// others close or open), or was the last and left the answer short of that count.
func withPage(a securityAnswer, page alertPage) securityAnswer {
	out := a.alerts
	a.cursor = ""

	if !page.listed {
		out.Partial, out.Problem = true, cmp.Or(out.Problem, page.problem)
		a.alerts = out

		return a
	}

	seen := make(map[int]bool, len(out.Alerts)+len(page.alerts))
	for _, alert := range out.Alerts {
		seen[alert.Number] = true
	}

	for _, alert := range page.alerts {
		if !seen[alert.Number] {
			seen[alert.Number] = true
			out.Alerts = append(out.Alerts, alert)
		}
	}

	out.Truncated, a.cursor = page.more, page.cursor

	if page.inPart || page.total != out.Open || (!page.more && len(out.Alerts) < out.Open) {
		out.Partial, out.Problem = true, cmp.Or(out.Problem, page.problem)
	}

	a.alerts = out

	return a
}

// fetchAlertPages sends one page query and returns its pages by repository key.
func (c *Client) fetchAlertPages(ctx context.Context, tok Token, asks []alertPageAsk) (map[string]alertPage, error) {
	query, err := alertPagesQuery(asks)
	if err != nil {
		return nil, err
	}

	resp, _, err := postGraphQL[map[string]json.RawMessage](ctx, c, tok, "security alert pages",
		graphQLRequest{Query: query}, aboutOneRepository)
	if err != nil {
		return nil, err
	}

	out := make(map[string]alertPage, len(asks))

	for i, ask := range asks {
		alias := batchAlias(securityRepoPrefix, i)

		page, err := readAlertPage(ask.repo, (*resp.Data)[alias], errorsAbout(resp.Errors, alias))
		if err != nil {
			return nil, fmt.Errorf("%w: decode a page of the security alerts of %s: %w", ErrMalformedResponse, ask.repo, err)
		}

		out[ask.repo.Key()] = page
	}

	return out, nil
}

// readAlertPage reads raw, the answer about repository r in a page query, given errs, the
// errors about it: a page not listed when it, or its alerts, came back null.
func readAlertPage(r repo.Name, raw json.RawMessage, errs []graphQLError) (alertPage, error) {
	if isNull(raw) {
		return alertPage{problem: firstProblem(errs)}, nil
	}

	var answer struct {
		VulnerabilityAlerts *graphQLVulnerabilityAlerts `json:"vulnerabilityAlerts"`
	}

	if err := json.Unmarshal(raw, &answer); err != nil {
		return alertPage{}, err
	}

	listed := answer.VulnerabilityAlerts
	if listed == nil {
		return alertPage{problem: firstProblem(errs)}, nil
	}

	alerts, dropped := listed.alerts(r)

	return alertPage{
		listed: true, problem: firstProblem(errs), inPart: len(errs) > 0 || dropped > 0, total: listed.TotalCount,
		alerts: alerts, cursor: listed.nextCursor(), more: listed.PageInfo.HasNextPage,
	}, nil
}

// alertPagesQuery asks about each repository of asks under its own alias, for the page of
// its open alerts that starts at its cursor. The repository is written by repoField and the
// cursor by graphQLString, so neither can break out of its argument.
func alertPagesQuery(asks []alertPageAsk) (string, error) {
	var b strings.Builder

	b.WriteString("query SecurityAlertPages {\n")

	for i, ask := range asks {
		field, err := repoField(batchAlias(securityRepoPrefix, i), ask.repo)
		if err != nil {
			return "", err
		}

		cursor, err := graphQLString(ask.cursor)
		if err != nil {
			return "", fmt.Errorf("encode the cursor of %s's alerts: %w", ask.repo, err)
		}

		fmt.Fprintf(&b, securityPageField, field, securityAlertsMax, cursor, securityAlertsSelection)
	}

	// The query's own cost, so the API budget counts it; the key is not an alias, so no
	// repository looks it up.
	b.WriteString("  rateLimit { cost }\n}\n")
	b.WriteString(securityAlertFragment)

	return b.String(), nil
}
