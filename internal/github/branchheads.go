package github

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/repo"
)

// branchHeadsBatch is how many repositories one branch heads query asks about: each reads a ref
// or two and nothing under them, so a query of 125 repositories costs one point, and one
// GitHub gives up on as too slow is halved all the same (sendHalving). branchHeadsPrefix is what
// the query asks about each repository under, with its index, as in r0.
const (
	branchHeadsBatch    = 100
	branchHeadsParallel = statesParallel
	branchHeadsPrefix   = "r"
)

// branchHeadsFragment is what the branch heads query reads of each repository: its default
// branch and that branch's newest commit.
const branchHeadsFragment = `
fragment BranchHeadFields on Repository {
  defaultBranchRef { name target { oid } }
}
`

// BranchHeadsRequest asks for a repository's default branch and its newest commit, and,
// when Branch is set, for that branch's newest commit too, as a base branch other than the
// default one.
type BranchHeadsRequest struct {
	Repo   repo.Name
	Branch string
}

// BranchHeads is where a repository's branches are on GitHub now.
type BranchHeads struct {
	// Default is the default branch, and DefaultOID its newest commit; both "" for an
	// empty repository.
	Default    string
	DefaultOID string

	// BranchOID is the newest commit of the branch the request named, "" when it named
	// none, or the repository has no such branch.
	BranchOID string
}

// FetchBranchHeads reads where the default branch of each request's repository is, and the
// branch the request names, so a caller can tell which clones are behind without asking
// each one's origin. The answers are keyed by repo.Name.Key, and a repository is asked
// about once: a later request for it is dropped. A repository GitHub can't find, or won't
// show the token, is left out; any other error fails the whole call. Requests go out in
// batches of branchHeadsBatch, a point each, at most branchHeadsParallel at a time.
func (c *Client) FetchBranchHeads(
	ctx context.Context, tok Token, reqs []BranchHeadsRequest,
) (map[string]BranchHeads, error) {
	asks := uniqueBy(reqs, func(r BranchHeadsRequest) string { return r.Repo.Key() })

	out, err := fanOut(ctx, slices.Collect(slices.Chunk(asks, branchHeadsBatch)), branchHeadsParallel,
		func(ctx context.Context, batch []BranchHeadsRequest) (map[string]BranchHeads, error) {
			return sendHalving(ctx, batch, func(ctx context.Context, asks []BranchHeadsRequest) (map[string]BranchHeads, error) {
				return c.fetchBranchHeads(ctx, tok, asks)
			})
		})
	if err != nil {
		return nil, Redact(err, tok)
	}

	return out, nil
}

// fetchBranchHeads sends one branch heads query and returns its answers by repository key.
func (c *Client) fetchBranchHeads(
	ctx context.Context, tok Token, reqs []BranchHeadsRequest,
) (map[string]BranchHeads, error) {
	query, err := branchHeadsQuery(reqs)
	if err != nil {
		return nil, err
	}

	resp, _, err := postGraphQL[branchHeadsData](ctx, c, tok, "branch heads", graphQLRequest{Query: query}, unlessHidden)
	if err != nil {
		return nil, err
	}

	out := make(map[string]BranchHeads, len(reqs))

	for i, req := range reqs {
		if r := (*resp.Data)[batchAlias(branchHeadsPrefix, i)]; r != nil {
			out[req.Repo.Key()] = r.heads()
		}
	}

	return out, nil
}

// branchHeadsQuery asks about each request's repository under its own alias. The
// repository is written by repoField and the branch by graphQLString, so neither can break
// out of its argument.
func branchHeadsQuery(reqs []BranchHeadsRequest) (string, error) {
	var b strings.Builder

	b.WriteString("query BranchHeads {\n")

	for i, req := range reqs {
		field, err := repoField(batchAlias(branchHeadsPrefix, i), req.Repo)
		if err != nil {
			return "", err
		}

		fmt.Fprintf(&b, "  %s { ...BranchHeadFields", field)

		if req.Branch != "" {
			ref, err := graphQLString("refs/heads/" + req.Branch)
			if err != nil {
				return "", fmt.Errorf("encode the branch of %s: %w", req.Repo, err)
			}

			fmt.Fprintf(&b, " branch: ref(qualifiedName: %s) { target { oid } }", ref)
		}

		b.WriteString(" }\n")
	}

	// The query's own cost, so the API budget counts it; the key is not an alias, so no
	// repository looks it up.
	b.WriteString("  rateLimit { cost }\n}\n")
	b.WriteString(branchHeadsFragment)

	return b.String(), nil
}

// branchHeadsData is the branch heads query's data object: one aliased repository each,
// null when GitHub could not find it or would not show it.
type branchHeadsData map[string]*branchHeadsRepo

// branchHeadsRepo is one aliased repository. GitHub's nulls decode to nil.
type branchHeadsRepo struct {
	DefaultBranchRef *struct {
		Name   string         `json:"name"`
		Target *branchHeadRef `json:"target"`
	} `json:"defaultBranchRef"`
	Branch *struct {
		Target *branchHeadRef `json:"target"`
	} `json:"branch"`
}

// branchHeadRef is the commit a branch points at.
type branchHeadRef struct {
	OID string `json:"oid"`
}

// heads converts one repository's answer.
func (r *branchHeadsRepo) heads() BranchHeads {
	var out BranchHeads

	if ref := r.DefaultBranchRef; ref != nil {
		out.Default, out.DefaultOID = ref.Name, ref.Target.oid()
	}

	if r.Branch != nil {
		out.BranchOID = r.Branch.Target.oid()
	}

	return out
}

// oid is the commit's ID, "" for none.
func (h *branchHeadRef) oid() string {
	if h == nil {
		return ""
	}

	return h.OID
}
