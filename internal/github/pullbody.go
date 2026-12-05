package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/mrz1836/nilbox/internal/item"
)

// PullBody is a pull request's description as GitHub holds it now, with what the viewer
// may do with it.
type PullBody struct {
	// Body is the description, "" for none.
	Body string

	// Open reports a pull request neither merged nor closed.
	Open bool

	// CanUpdate reports that the viewer may edit the pull request (viewerCanUpdate), its
	// description among it.
	CanUpdate bool

	// Gone reports a pull request GitHub could not find, or the viewer cannot see.
	Gone bool

	// UpdatedAt is the pull request's last activity, as GitHub stamps it (updatedAt), zero
	// when it didn't say: a caller about to write tells from it whether anything happened
	// since it last read the pull request.
	UpdatedAt time.Time
}

// pullBodyQuery reads a pull request's description, its state, whether the viewer may edit
// it, and its last activity: one point.
const pullBodyQuery = `query PullBody($id: ID!) {
  node(id: $id) {
    __typename
    ... on PullRequest { body state viewerCanUpdate updatedAt }
  }
  rateLimit { cost remaining resetAt limit used }
}`

// pullBodyData is the description query's answer.
type pullBodyData struct {
	Node      json.RawMessage  `json:"node"`
	RateLimit graphQLRateLimit `json:"rateLimit"`
}

// FetchPullBody reads the description of the pull request with node ID id, whether it is
// open, and whether the viewer may edit it, with one GraphQL query (one point). A caller
// reads it right before an edit (EditPullBody), so the edit starts from what GitHub holds
// then, and changes only its own part of it: GitHub takes no version to pin an edit to. A
// pull request GitHub can't find is Gone.
func (c *Client) FetchPullBody(ctx context.Context, tok Token, id string) (*PullBody, error) {
	body, err := c.fetchPullBody(ctx, tok, id)

	return body, Redact(err, tok)
}

// EditPullBody sets the description of the pull request ref to body, with one REST request
// (PATCH /repos/{owner}/{repo}/pulls/{number}) through the write gate, as ClosePull closes
// one. Only the description changes. It returns when GitHub says the pull request was last
// updated, the edit's own time, zero when the answer doesn't say. A refusal is worded as an
// edit of the description (describeError).
func (c *Client) EditPullBody(ctx context.Context, tok Token, ref item.Ref, body string) (time.Time, error) {
	at, err := c.editPullBody(ctx, tok, ref, body)

	return at, Redact(err, tok)
}

// fetchPullBody sends the description query and decodes its answer.
func (c *Client) fetchPullBody(ctx context.Context, tok Token, id string) (*PullBody, error) {
	if id == "" {
		return nil, fmt.Errorf("%w: no node ID", ErrInvalidItemRef)
	}

	req := graphQLRequest{Query: pullBodyQuery, Variables: map[string]any{"id": id}}

	resp, _, err := postGraphQL[pullBodyData](ctx, c, tok, "pull request description", req, unlessData)
	if err != nil {
		return nil, err
	}

	gone, err := goneNode(&graphQLResponse[itemData]{Data: &itemData{Node: resp.Data.Node}, Errors: resp.Errors})

	switch {
	case err != nil:
		return nil, err
	case gone:
		return &PullBody{Gone: true}, nil
	}

	var node struct {
		TypeName        string    `json:"__typename"`
		Body            string    `json:"body"`
		State           string    `json:"state"`
		ViewerCanUpdate bool      `json:"viewerCanUpdate"`
		UpdatedAt       time.Time `json:"updatedAt"`
	}

	if err = json.Unmarshal(resp.Data.Node, &node); err != nil {
		return nil, fmt.Errorf("%w: decode the description of node %s: %w", ErrMalformedResponse, id, err)
	}

	if node.TypeName != "PullRequest" {
		return nil, fmt.Errorf("%w: node %s is a %q, not a pull request", ErrMalformedResponse, id, node.TypeName)
	}

	return &PullBody{
		Body: node.Body, Open: node.State == StateOpen, CanUpdate: node.ViewerCanUpdate, UpdatedAt: node.UpdatedAt.UTC(),
	}, nil
}

// editPullBody checks the description, sends it, and reads when GitHub stamped the edit.
func (c *Client) editPullBody(ctx context.Context, tok Token, ref item.Ref, body string) (time.Time, error) {
	if err := validateRef(ref); err != nil {
		return time.Time{}, err
	}

	if err := validateBody(body, false); err != nil {
		return time.Time{}, err
	}

	payload, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		return time.Time{}, fmt.Errorf("encode the description: %w", err)
	}

	raw, err := c.edit(ctx, tok, http.MethodPatch, pullPath(ref), payload)
	if err != nil {
		return time.Time{}, describeError(ref, fmt.Errorf("edit the description of %s: %w", ref, err))
	}

	return pullUpdatedAt(raw), nil
}

// pullUpdatedAt reads when GitHub stamped an edit of a pull request from its answer, raw:
// zero when the answer doesn't say or can't be read, since the edit went through either way.
func pullUpdatedAt(raw []byte) time.Time {
	var answer struct {
		UpdatedAt time.Time `json:"updated_at"`
	}

	if json.Unmarshal(raw, &answer) != nil {
		return time.Time{}
	}

	return answer.UpdatedAt.UTC()
}

// describeError gives a refused edit of ref's description words the user can act on,
// keeping err's chain: it merges nothing and is pinned to nothing (refusedAs).
func describeError(ref item.Ref, err error) error {
	return refusedAs(ref, err, refusal{
		missed: "its description wasn't changed", verb: "change the description of",
		unsaid: "editing it needs write access to the repository",
	})
}
