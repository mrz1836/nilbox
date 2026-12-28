package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// GitHub closes the whole REST issues API on a security advisory's temporary private fork
// (repo.Name.Advisory), even to an admin: GET .../issues/{number}, every edit under it, and
// GET .../assignees all answer 404, while .../pulls answers, and so does GraphQL, which says
// the pull request can be updated and who can be assigned to it. So on such a fork, a pull
// request's assignees, labels, and conversation comments, which the REST API keeps at the
// issues endpoint, change through GraphQL mutations instead: one query of one point for the
// node IDs a mutation takes (fetchForkIDs), then the mutation, through mutate and the write
// gate as any other. Every other repository keeps its one REST request.

// advisoryFork reports a repository that is a security advisory's temporary private fork, by
// its name.
func advisoryFork(name repo.Name) bool {
	_, _, fork := name.Advisory()

	return fork
}

// ErrAdvisoryFork is returned, before anything is sent, for what GitHub does with no pull
// request on a security advisory's temporary private fork: merge it, turn on its auto-merge,
// or update its branch.
var ErrAdvisoryFork = errors.New("GitHub doesn't do that on a security advisory's private fork")

// What the app says of what GitHub does with no pull request on an advisory's fork.
const (
	// AdvisoryForkMerge says where its pull requests merge: GitHub merges every open one at
	// once, from the advisory's page, and has no API for it.
	AdvisoryForkMerge = "GitHub merges this only from its security advisory's page."

	// AdvisoryForkUpdate says why its branch can't be updated: it merges into another
	// repository, the public one, whose newer commits the fork doesn't have.
	AdvisoryForkUpdate = "GitHub doesn't update a branch on a security advisory's private fork."
)

// refuseAdvisoryMerge refuses a merge of ref, or its auto-merge, on an advisory fork, worded,
// as one GitHub won't merge (ErrNotMergeable): the backstop beneath the review sheet, which
// offers neither there, for every caller.
func refuseAdvisoryMerge(ref item.Ref) error {
	if !advisoryFork(ref.Repo) {
		return nil
	}

	return uierr.New(AdvisoryForkMerge, fmt.Errorf("merge %s: %w: %w", ref, ErrAdvisoryFork, ErrNotMergeable))
}

// refuseAdvisoryUpdate refuses an update of ref's branch on an advisory fork, worded, as
// refuseAdvisoryMerge does a merge.
func refuseAdvisoryUpdate(ref item.Ref) error {
	if !advisoryFork(ref.Repo) {
		return nil
	}

	return uierr.New(AdvisoryForkUpdate, fmt.Errorf("update the branch of %s: %w", ref, ErrAdvisoryFork))
}

// forkItemFields are what an advisory fork's query and mutations read of an issue or a pull
// request: its node ID, its last activity, its assignees (all of them, since GitHub assigns
// MaxAssignees at most), and its first hundred labels.
const forkItemFields = `id updatedAt assignees(first: 10) { nodes { login } } labels(first: 100) { nodes { name color } }`

// forkItemSelection selects forkItemFields of an issue or a pull request, whichever the node is.
const forkItemSelection = `{ ... on Issue { ` + forkItemFields + ` } ... on PullRequest { ` + forkItemFields + ` } }`

// The mutations an advisory fork's edits send, each answering with the item as it stands
// after it (forkItemSelection), and the comment's mutation with the comment.
const (
	forkAssignMutation = `mutation ForkAssign($id: ID!, $ids: [ID!]!) {
  addAssigneesToAssignable(input: {assignableId: $id, assigneeIds: $ids}) { assignable ` + forkItemSelection + ` }
}`

	forkUnassignMutation = `mutation ForkUnassign($id: ID!, $ids: [ID!]!) {
  removeAssigneesFromAssignable(input: {assignableId: $id, assigneeIds: $ids}) { assignable ` + forkItemSelection + ` }
}`

	forkLabelMutation = `mutation ForkLabel($id: ID!, $ids: [ID!]!) {
  addLabelsToLabelable(input: {labelableId: $id, labelIds: $ids}) { labelable ` + forkItemSelection + ` }
}`

	forkUnlabelMutation = `mutation ForkUnlabel($id: ID!, $ids: [ID!]!) {
  removeLabelsFromLabelable(input: {labelableId: $id, labelIds: $ids}) { labelable ` + forkItemSelection + ` }
}`

	forkCommentMutation = `mutation ForkComment($id: ID!, $body: String!) {
  addComment(input: {subjectId: $id, body: $body}) { commentEdge { node { fullDatabaseId url createdAt } } }
}`
)

// forkItem is an issue or a pull request as an advisory fork's query or mutation reads it.
type forkItem struct {
	ID        string        `json:"id"`
	UpdatedAt time.Time     `json:"updatedAt"`
	Assignees graphQLPeople `json:"assignees"`
	Labels    struct {
		Nodes []*struct {
			Name  string `json:"name"`
			Color string `json:"color"`
		} `json:"nodes"`
	} `json:"labels"`
}

// edited is the item's assignees after an assignee edit, never nil.
func (f *forkItem) edited() *Edited {
	out := &Edited{UpdatedAt: f.UpdatedAt.UTC(), Assignees: []string{}}

	for _, n := range f.Assignees.Nodes {
		if n != nil && n.Login != "" {
			out.Assignees = append(out.Assignees, n.Login)
		}
	}

	return out
}

// labels are the item's labels, never nil.
func (f *forkItem) labels() []Label {
	out := make([]Label, 0, len(f.Labels.Nodes))

	for _, n := range f.Labels.Nodes {
		if n != nil && n.Name != "" {
			out = append(out, Label{Name: n.Name, Color: labelColor(n.Color)})
		}
	}

	return out
}

// forkIDs is what fetchForkIDs read: the item as it stands, and the node IDs of the people
// and the labels it was asked for, by the login or name asked, those GitHub had none for
// left out.
type forkIDs struct {
	item   *forkItem
	people map[string]string
	labels map[string]string
}

// ids are the node IDs of names in order, from byName, those it has none for left out.
func ids(names []string, byName map[string]string) []string {
	out := make([]string, 0, len(names))

	for _, name := range names {
		if id := byName[name]; id != "" {
			out = append(out, id)
		}
	}

	return out
}

// fetchForkIDs reads, with one GraphQL query of one point, the issue or pull request ref as
// it stands (forkItemFields), and the node IDs of the people logins and of the repository's
// labels names, each under an alias of its own (u0, u1, ... and l0, l1, ...). A login GitHub
// has no account for and a label the repository doesn't have are left out of the IDs: GitHub
// answers the one as not found and the other as nothing, and the edit then leaves them out,
// which its caller's check of GitHub's answer names. An item GitHub can't find is ErrPullGone
// or ErrIssueGone, worded.
func (c *Client) fetchForkIDs(ctx context.Context, tok Token, ref item.Ref, logins, labels []string) (*forkIDs, error) {
	_, gone, err := nodeOf(ref.Kind)
	if err != nil {
		return nil, err
	}

	resp, _, err := postGraphQL[map[string]json.RawMessage](ctx, c, tok, "advisory fork IDs",
		forkIDsRequest(ref, logins, labels), unlessNotFound)
	if err != nil {
		return nil, err
	}

	return decodeForkIDs(ref, gone, *resp.Data, logins, labels)
}

// forkIDsRequest is fetchForkIDs' query of the item ref, the people logins (u0, u1, ...),
// and the labels names (l0, l1, ...), each passed as a variable of its own.
func forkIDsRequest(ref item.Ref, logins, labels []string) graphQLRequest {
	var users, labelAliases strings.Builder

	params := make([]string, 0, 3+len(logins)+len(labels))
	params = append(params, "$owner: String!", "$name: String!", "$number: Int!")
	vars := map[string]any{"owner": ref.Repo.Owner, "name": ref.Repo.Repo, "number": ref.Number}

	for i, login := range logins {
		alias := "u" + strconv.Itoa(i)
		params = append(params, "$"+alias+": String!")
		vars[alias] = login
		fmt.Fprintf(&users, "  %s: user(login: $%s) { id }\n", alias, alias)
	}

	for i, name := range labels {
		alias := "l" + strconv.Itoa(i)
		params = append(params, "$"+alias+": String!")
		vars[alias] = name
		fmt.Fprintf(&labelAliases, "    %s: label(name: $%s) { id }\n", alias, alias)
	}

	query := "query ForkIDs(" + strings.Join(params, ", ") + ") {\n" +
		"  repository(owner: $owner, name: $name) {\n" +
		"    issueOrPullRequest(number: $number) " + forkItemSelection + "\n" +
		labelAliases.String() +
		"  }\n" +
		users.String() +
		"  rateLimit { cost remaining resetAt limit used }\n}"

	return graphQLRequest{Query: query, Variables: vars}
}

// decodeForkIDs reads fetchForkIDs' answer, data, of the item ref, the people logins, and the
// labels names; an item it holds none of is gone, worded.
func decodeForkIDs(ref item.Ref, gone error, data map[string]json.RawMessage, logins, labels []string) (*forkIDs, error) {
	var repository map[string]json.RawMessage
	if err := decodeNullable(data["repository"], &repository); err != nil {
		return nil, fmt.Errorf("%w: decode the repository of %s: %w", ErrMalformedResponse, ref, err)
	}

	var found *forkItem
	if err := decodeNullable(repository["issueOrPullRequest"], &found); err != nil {
		return nil, fmt.Errorf("%w: decode %s: %w", ErrMalformedResponse, ref, err)
	}

	if found == nil || found.ID == "" {
		return nil, uierr.New(fmt.Sprintf("GitHub could not find %s, or your account cannot see it.", ref),
			fmt.Errorf("read %s: %w", ref, gone))
	}

	out := &forkIDs{item: found, people: map[string]string{}, labels: map[string]string{}}

	for i, login := range logins {
		if id := nodeID(data["u"+strconv.Itoa(i)]); id != "" {
			out.people[login] = id
		}
	}

	for i, name := range labels {
		if id := nodeID(repository["l"+strconv.Itoa(i)]); id != "" {
			out.labels[name] = id
		}
	}

	return out, nil
}

// decodeNullable decodes raw into into, leaving into as it was when raw is missing or null.
func decodeNullable(raw json.RawMessage, into any) error {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}

	return json.Unmarshal(raw, into)
}

// nodeID is the ID of a node read as { id }, or "" when GitHub answered none.
func nodeID(raw json.RawMessage) string {
	var node *struct {
		ID string `json:"id"`
	}

	if decodeNullable(raw, &node) != nil || node == nil {
		return ""
	}

	return node.ID
}

// forkEditData is the data of an advisory fork's assignee or label mutation, under the
// field each one names.
type forkEditData struct {
	AddAssignees *struct {
		Assignable *forkItem `json:"assignable"`
	} `json:"addAssigneesToAssignable"`
	RemoveAssignees *struct {
		Assignable *forkItem `json:"assignable"`
	} `json:"removeAssigneesFromAssignable"`
	AddLabels *struct {
		Labelable *forkItem `json:"labelable"`
	} `json:"addLabelsToLabelable"`
	RemoveLabels *struct {
		Labelable *forkItem `json:"labelable"`
	} `json:"removeLabelsFromLabelable"`
}

// after is the item as the mutation's answer leaves it, or nil when it holds none.
func (d *forkEditData) after() *forkItem {
	switch {
	case d.AddAssignees != nil:
		return d.AddAssignees.Assignable
	case d.RemoveAssignees != nil:
		return d.RemoveAssignees.Assignable
	case d.AddLabels != nil:
		return d.AddLabels.Labelable
	case d.RemoveLabels != nil:
		return d.RemoveLabels.Labelable
	default:
		return nil
	}
}

// forkEdit sends the mutation query, named name, of the item with node ID id with the node
// IDs nodes, and returns the item as GitHub's answer leaves it. A refusal is worded as change
// (forkRefusal).
func (c *Client) forkEdit(
	ctx context.Context, tok Token, ref item.Ref, name, change, query, id string, nodes []string,
) (*forkItem, error) {
	req := graphQLRequest{Query: query, Variables: map[string]any{"id": id, "ids": nodes}}

	data, err := mutate[forkEditData](ctx, c, tok, name, req)
	if err != nil {
		return nil, forkRefusal(ref, change, err)
	}

	after := data.after()
	if after == nil {
		return nil, fmt.Errorf("%w: the answer to %s has no %s", ErrMalformedResponse, change, kindWords(ref.Kind))
	}

	return after, nil
}

// forkAssigneesEdit assigns logins to the item ref on an advisory fork, or takes them off it
// (add false), as assigneesEdit does through REST elsewhere, and returns the item's assignees
// after. When GitHub has an account for none of logins, nothing is sent, and the item's
// assignees as read answer, which the caller's check of them words.
func (c *Client) forkAssigneesEdit(ctx context.Context, tok Token, ref item.Ref, add bool, logins []string) (*Edited, error) {
	query, name, change := forkAssignMutation, "assign", "assign "+strings.Join(logins, ", ")+" to "+ref.String()
	if !add {
		query, name, change = forkUnassignMutation, "unassign", "unassign "+strings.Join(logins, ", ")+" from "+ref.String()
	}

	found, err := c.fetchForkIDs(ctx, tok, ref, logins, nil)
	if err != nil {
		return nil, forkRefusal(ref, change, err)
	}

	people := ids(logins, found.people)
	if len(people) == 0 {
		return found.item.edited(), nil
	}

	after, err := c.forkEdit(ctx, tok, ref, name, change, query, found.item.ID, people)
	if err != nil {
		return nil, err
	}

	return after.edited(), nil
}

// forkLabelsEdit adds the labels names to the item ref on an advisory fork, or takes them off
// it (add false), as addLabels and removeLabel do through REST elsewhere, and returns its
// labels after. A label the repository doesn't have is left out, so when it has none of names
// nothing is sent, and the item's labels as read answer: adding one, the caller's check names
// it, and taking one off leaves the item as asked.
func (c *Client) forkLabelsEdit(ctx context.Context, tok Token, ref item.Ref, add bool, names []string) ([]Label, error) {
	query, name, change := forkLabelMutation, "label", "label "+ref.String()
	if !add {
		query, name, change = forkUnlabelMutation, "unlabel", "take "+quotedList(names)+" off "+ref.String()
	}

	found, err := c.fetchForkIDs(ctx, tok, ref, nil, names)
	if err != nil {
		return nil, forkRefusal(ref, change, err)
	}

	labels := ids(names, found.labels)
	if len(labels) == 0 {
		return found.item.labels(), nil
	}

	after, err := c.forkEdit(ctx, tok, ref, name, change, query, found.item.ID, labels)
	if err != nil {
		return nil, err
	}

	return after.labels(), nil
}

// forkCommentData is the data of the comment's mutation.
type forkCommentData struct {
	AddComment *struct {
		CommentEdge *struct {
			Node *struct {
				FullDatabaseID json.RawMessage `json:"fullDatabaseId"`
				URL            string          `json:"url"`
				CreatedAt      time.Time       `json:"createdAt"`
			} `json:"node"`
		} `json:"commentEdge"`
	} `json:"addComment"`
}

// forkComment posts body as a comment on the item ref's conversation on an advisory fork, as
// addComment does through REST elsewhere, and returns the comment GitHub made.
func (c *Client) forkComment(ctx context.Context, tok Token, ref item.Ref, body string) (*Comment, error) {
	change := "take your comment on " + ref.String()

	found, err := c.fetchForkIDs(ctx, tok, ref, nil, nil)
	if err != nil {
		return nil, forkRefusal(ref, change, err)
	}

	req := graphQLRequest{Query: forkCommentMutation, Variables: map[string]any{"id": found.item.ID, "body": body}}

	data, err := mutate[forkCommentData](ctx, c, tok, "comment", req)
	if err != nil {
		return nil, forkRefusal(ref, change, err)
	}

	if data.AddComment == nil || data.AddComment.CommentEdge == nil || data.AddComment.CommentEdge.Node == nil {
		return nil, fmt.Errorf("%w: the answer to the comment on %s has no comment", ErrMalformedResponse, ref)
	}

	node := data.AddComment.CommentEdge.Node

	id, err := bigInt(node.FullDatabaseID)
	if err != nil {
		return nil, fmt.Errorf("%w: decode the comment on %s: %w", ErrMalformedResponse, ref, err)
	}

	return &Comment{ID: id, URL: node.URL, CreatedAt: node.CreatedAt.UTC()}, nil
}

// bigInt reads a GraphQL BigInt, which GitHub writes as a string of digits, or as a number.
func bigInt(raw json.RawMessage) (int64, error) {
	text := strings.Trim(string(bytes.TrimSpace(raw)), `"`)

	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("the ID %q is not a whole number: %w", text, err)
	}

	return n, nil
}

// forkRefusal words a refused change of the item ref on an advisory fork, keeping err's
// chain: GitHub's own words for a GraphQL refusal, as for a pull request the account may not
// change, and otherwise as any edit is (editError). An error already worded keeps its words.
func forkRefusal(ref item.Ref, change string, err error) error {
	if _, worded := errors.AsType[*uierr.Error](err); worded {
		return err
	}

	failed, ok := errors.AsType[*queryError](err)
	if !ok || failed.limited {
		return editError(ref, err)
	}

	return uierr.New(fmt.Sprintf("GitHub didn't %s: %s", change, sentence(failed.message)), err)
}
