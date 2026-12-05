package github

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// markReadyMutation marks a draft pull request ready for review, and convertToDraftMutation
// turns one back into a draft; each answers with whether the pull request is a draft after,
// and its last activity, the change included. GitHub's REST API changes neither.
const (
	markReadyMutation = `mutation MarkReady($id: ID!) {
  markPullRequestReadyForReview(input: {pullRequestId: $id}) { pullRequest { isDraft updatedAt } }
}`

	convertToDraftMutation = `mutation ConvertToDraft($id: ID!) {
  convertPullRequestToDraft(input: {pullRequestId: $id}) { pullRequest { isDraft updatedAt } }
}`
)

// draftData is either mutation's data: the pull request as it stands after it.
type draftData struct {
	MarkPullRequestReadyForReview *draftAnswer `json:"markPullRequestReadyForReview"`
	ConvertPullRequestToDraft     *draftAnswer `json:"convertPullRequestToDraft"`
}

// draftAnswer is a draft mutation's answer.
type draftAnswer struct {
	PullRequest *struct {
		IsDraft   bool      `json:"isDraft"`
		UpdatedAt time.Time `json:"updatedAt"`
	} `json:"pullRequest"`
}

// MarkPullReady marks the draft pull request ref, with node ID nodeID, ready for review,
// with one GraphQL mutation through the write gate (mutate): GitHub then asks the reviewers
// its rules name, such as code owners, as it does for a pull request opened ready. It
// returns the pull request's last activity on GitHub after the change, as GitHub answered
// (zero when it didn't say). An answer that still holds a draft returns ErrEditIgnored, and
// a refusal is worded as this change (draftError). GitHub takes no head to pin it to, so a
// caller reads the head first (FetchMergeState).
func (c *Client) MarkPullReady(ctx context.Context, tok Token, ref item.Ref, nodeID string) (time.Time, error) {
	at, err := c.setDraft(ctx, tok, ref, nodeID, false)

	return at, Redact(err, tok)
}

// ConvertPullToDraft turns the pull request ref, with node ID nodeID, back into a draft,
// with one GraphQL mutation through the write gate, as MarkPullReady marks one ready, and
// returns its last activity after the change as MarkPullReady does: a draft can't merge
// until it is marked ready again.
func (c *Client) ConvertPullToDraft(ctx context.Context, tok Token, ref item.Ref, nodeID string) (time.Time, error) {
	at, err := c.setDraft(ctx, tok, ref, nodeID, true)

	return at, Redact(err, tok)
}

// setDraft checks the request, sends the mutation that leaves the pull request a draft or
// not (draft), checks GitHub's answer, and returns the pull request's last activity after
// the change, as the answer says.
func (c *Client) setDraft(ctx context.Context, tok Token, ref item.Ref, nodeID string, draft bool) (time.Time, error) {
	if err := validateRef(ref); err != nil {
		return time.Time{}, err
	}

	if nodeID == "" {
		return time.Time{}, fmt.Errorf("%w: no node ID", ErrInvalidItemRef)
	}

	query, name, change := markReadyMutation, "ready for review", "mark "+ref.String()+" ready for review"
	if draft {
		query, name, change = convertToDraftMutation, "convert to draft", "convert "+ref.String()+" to a draft"
	}

	data, err := mutate[draftData](ctx, c, tok, name, graphQLRequest{Query: query, Variables: map[string]any{"id": nodeID}})
	if err != nil {
		return time.Time{}, draftError(ref, change, fmt.Errorf("%s: %w", change, err))
	}

	answer := data.MarkPullRequestReadyForReview
	if draft {
		answer = data.ConvertPullRequestToDraft
	}

	if answer == nil || answer.PullRequest == nil {
		return time.Time{}, fmt.Errorf("%w: the answer to %s has no pull request", ErrMalformedResponse, change)
	}

	if answer.PullRequest.IsDraft != draft {
		return time.Time{}, uierr.New(fmt.Sprintf("GitHub didn't %s.", change), fmt.Errorf("%s: %w", change, ErrEditIgnored))
	}

	return answer.PullRequest.UpdatedAt.UTC(), nil
}

// draftError gives a refused change of the pull request ref's draft, change, a message the
// user can act on, keeping err's chain: GitHub's own words for a GraphQL refusal, as for a
// pull request no longer open or an account GitHub doesn't let change it, and otherwise as
// a close words one (refusedAs), never as a merge GitHub won't make or a push.
func draftError(ref item.Ref, change string, err error) error {
	failed, ok := errors.AsType[*queryError](err)
	if !ok || failed.limited {
		return refusedAs(ref, err, refusal{
			missed: "its draft status wasn't changed", verb: "change the draft status of",
			unsaid: "your account may not be allowed to change it",
		})
	}

	return uierr.New(fmt.Sprintf("GitHub didn't %s: %s", change, failed.message), err)
}
