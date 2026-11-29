package github

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

// The Security tab's blast radius matches the user's clones against every range of
// versions a Go advisory covers, which may be more than the alerts it holds name (one range
// per major version, say). AdvisoryRanges reads them, each advisory under advisoryPrefix
// and its index, as in a0, at most advisoryBatch a query: each is one connection, so a full
// query costs a point.
const (
	advisoryBatch     = 50
	advisoryRangesMax = 25
	advisoryPrefix    = "a"
)

// advisoryField is what AdvisoryRanges asks of one advisory, with its alias, its GHSA ID
// written by graphQLString, and advisoryRangesMax in place of its verbs: its vulnerabilities
// in Go's ecosystem, each a package, the range of versions it covers, and the first that is
// fixed.
const advisoryField = "  %s: securityAdvisory(ghsaId: %s) {\n" +
	"    vulnerabilities(ecosystem: GO, first: %d) {\n" +
	"      nodes { package { name } vulnerableVersionRange firstPatchedVersion { identifier } }\n" +
	"      pageInfo { hasNextPage }\n" +
	"    }\n" +
	"  }\n"

// AdvisoryRange is one package a security advisory covers, in one range of its versions:
// the package, as golang.org/x/net, the range as GitHub writes it (< 0.31.0, or >= 1.0.0,
// < 1.2.3), and the first version that is fixed, "" when none is.
type AdvisoryRange struct {
	Package         string
	VulnerableRange string
	PatchedVersion  string
}

// AdvisoryRanges is what AdvisoryRanges read of one advisory: whether GitHub knows it, the
// ranges it covers in Go's ecosystem, at most advisoryRangesMax of them, and whether there
// are more (Truncated). Ranges is never nil.
type AdvisoryRanges struct {
	GHSA      string
	Found     bool
	Ranges    []AdvisoryRange
	Truncated bool
}

// AdvisoryRanges reads, for each GitHub advisory of ghsas, every range of versions it covers
// in Go's ecosystem (PurposeSecurityDependabot), each advisory under an alias of its own, at
// most advisoryBatch a query, so many advisories cost one request: by GHSA ID. An advisory
// GitHub doesn't know, or answers with an error, is there with Found false; an ID that
// isn't text is never asked about. A query that fails fails the read.
func (c *Client) AdvisoryRanges(ctx context.Context, tok Token, ghsas []string) (map[string]AdvisoryRanges, error) {
	ctx = WithPurpose(ctx, PurposeSecurityDependabot)

	ids := uniqueBy(slices.DeleteFunc(slices.Clone(ghsas), func(id string) bool {
		return id == "" || !utf8.ValidString(id)
	}), func(id string) string { return id })

	out := make(map[string]AdvisoryRanges, len(ids))

	for batch := range slices.Chunk(ids, advisoryBatch) {
		got, err := c.fetchAdvisoryRanges(ctx, tok, batch)
		if err != nil {
			return nil, Redact(err, tok)
		}

		maps.Copy(out, got)
	}

	return out, nil
}

// fetchAdvisoryRanges sends one query for ids and returns their answers by GHSA ID.
func (c *Client) fetchAdvisoryRanges(ctx context.Context, tok Token, ids []string) (map[string]AdvisoryRanges, error) {
	query, err := advisoryRangesQuery(ids)
	if err != nil {
		return nil, err
	}

	resp, _, err := postGraphQL[map[string]json.RawMessage](ctx, c, tok, "security advisories",
		graphQLRequest{Query: query}, aboutOneAdvisory)
	if err != nil {
		return nil, err
	}

	out := make(map[string]AdvisoryRanges, len(ids))

	for i, id := range ids {
		alias := batchAlias(advisoryPrefix, i)

		answer, err := advisoryRanges(id, (*resp.Data)[alias], errorsAbout(resp.Errors, alias))
		if err != nil {
			return nil, fmt.Errorf("%w: decode the advisory %s: %w", ErrMalformedResponse, id, err)
		}

		out[id] = answer
	}

	return out, nil
}

// advisoryRangesQuery asks about each of ids under its own alias, its ID written by
// graphQLString, so none can break out of its argument.
func advisoryRangesQuery(ids []string) (string, error) {
	var b strings.Builder

	b.WriteString("query SecurityAdvisories {\n")

	for i, id := range ids {
		arg, err := graphQLString(id)
		if err != nil {
			return "", fmt.Errorf("encode the advisory %q: %w", id, err)
		}

		fmt.Fprintf(&b, advisoryField, batchAlias(advisoryPrefix, i), arg, advisoryRangesMax)
	}

	// The query's own cost, so the API budget counts it.
	b.WriteString("  rateLimit { cost }\n}\n")

	return b.String(), nil
}

// aboutOneAdvisory fails an advisories query on any GraphQL error but one about a single
// advisory, which names one of their aliases first in its path and came with the others'
// data: such an error leaves only that alias, or a field under it, null.
func aboutOneAdvisory(e graphQLError, hasData bool) bool {
	return !hasData || !isBatchAlias(e.top(), advisoryPrefix)
}

// graphQLAdvisoryRanges is one aliased advisory of the query. GitHub's nulls decode to zero
// values, and a null object to nil.
type graphQLAdvisoryRanges struct {
	Vulnerabilities *struct {
		Nodes    []*graphQLVulnerabilityNode `json:"nodes"`
		PageInfo struct {
			HasNextPage bool `json:"hasNextPage"`
		} `json:"pageInfo"`
	} `json:"vulnerabilities"`
}

// advisoryRanges reads raw, the answer about the advisory id, given errs, the errors about
// it: not found when it is null, or carries an error, which may have left part of its
// ranges out; otherwise its ranges, each with a package and a range, in GitHub's order.
func advisoryRanges(id string, raw json.RawMessage, errs []graphQLError) (AdvisoryRanges, error) {
	out := AdvisoryRanges{GHSA: id, Ranges: []AdvisoryRange{}}

	if isNull(raw) || len(errs) > 0 {
		return out, nil
	}

	var a graphQLAdvisoryRanges
	if err := json.Unmarshal(raw, &a); err != nil {
		return AdvisoryRanges{}, err
	}

	if a.Vulnerabilities == nil {
		return out, nil
	}

	out.Found, out.Truncated = true, a.Vulnerabilities.PageInfo.HasNextPage

	for _, n := range a.Vulnerabilities.Nodes {
		if r, ok := n.advisoryRange(); ok {
			out.Ranges = append(out.Ranges, r)
		}
	}

	return out, nil
}

// graphQLVulnerabilityNode is one vulnerability of an advisory: a package, the range of its
// versions covered, and the first fixed one.
type graphQLVulnerabilityNode struct {
	Package *struct {
		Name string `json:"name"`
	} `json:"package"`
	VulnerableVersionRange string `json:"vulnerableVersionRange"`
	FirstPatchedVersion    *struct {
		Identifier string `json:"identifier"`
	} `json:"firstPatchedVersion"`
}

// advisoryRange converts n, false for a null node or one with no package or range.
func (n *graphQLVulnerabilityNode) advisoryRange() (AdvisoryRange, bool) {
	if n == nil || n.Package == nil || n.Package.Name == "" || n.VulnerableVersionRange == "" {
		return AdvisoryRange{}, false
	}

	r := AdvisoryRange{Package: n.Package.Name, VulnerableRange: n.VulnerableVersionRange}
	if n.FirstPatchedVersion != nil {
		r.PatchedVersion = n.FirstPatchedVersion.Identifier
	}

	return r, true
}
