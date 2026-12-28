package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/mrz1836/nilbox/internal/repo"
)

// Landed reports whether the default branch of r holds the commit oid, itself or in its
// history, with one REST request (GET /repos/{owner}/{repo}/compare/HEAD...{oid}). A commit
// GitHub doesn't know in r, as one that never left a private fork, answers 404 and isn't
// there. GraphQL's compare takes a commit too, but fails its whole query on one r doesn't
// have, which is the answer wanted here (seen in December 2026).
func (c *Client) Landed(ctx context.Context, tok Token, r repo.Name, oid string) (bool, error) {
	landed, err := c.landed(ctx, tok, r, oid)

	return landed, Redact(err, tok)
}

// landed checks the commit, sends the request, and reads the answer.
func (c *Client) landed(ctx context.Context, tok Token, r repo.Name, oid string) (bool, error) {
	if !r.Valid() {
		return false, fmt.Errorf("%w: %q", repo.ErrInvalid, r.String())
	}

	if err := validateHead(oid); err != nil {
		return false, err
	}

	path := "/repos/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Repo) + "/compare/HEAD..." + oid + "?per_page=1"

	raw, _, err := c.do(ctx, tok, http.MethodGet, path, nil)
	if status, ok := errors.AsType[*StatusError](err); ok && status.StatusCode == http.StatusNotFound {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("compare %s with %s: %w", oid, r, err)
	}

	// An answer that doesn't say how far ahead the commit is says nothing of it.
	var answer struct {
		AheadBy *int `json:"ahead_by"`
	}

	if err = json.Unmarshal(raw, &answer); err != nil || answer.AheadBy == nil {
		return false, fmt.Errorf("%w: decode the compare of %s with %s", ErrMalformedResponse, oid, r)
	}

	return *answer.AheadBy == 0, nil
}
