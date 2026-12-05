package core

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/inbox"
)

// errSampleGitHub is what the sample GitHub of a test answers every read with.
var errSampleGitHub = errors.New("the sample GitHub answered")

// sampleGitHub is a made-up GitHub for the inbox that answers its reads with
// errSampleGitHub and counts them, standing in for the inspector's. It implements only the
// reads a refresh starts with; any other call panics through the nil Client it embeds.
type sampleGitHub struct {
	inbox.Client

	mu    sync.Mutex
	reads int
}

// FetchInbox counts the read and fails it.
func (g *sampleGitHub) FetchInbox(context.Context, github.Token) (*github.Inbox, error) {
	return nil, g.read()
}

// FetchRateLimits counts the read and fails it.
func (g *sampleGitHub) FetchRateLimits(context.Context, github.Token) (*github.RateLimits, error) {
	return nil, g.read()
}

// read counts one read and returns its answer.
func (g *sampleGitHub) read() error {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.reads++

	return errSampleGitHub
}

// count is how many reads it answered.
func (g *sampleGitHub) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()

	return g.reads
}

// samplePictures is a made-up picture source that gives every login the same picture.
type samplePictures struct{}

// FetchLoginAvatar gives login the picture.
func (samplePictures) FetchLoginAvatar(context.Context, string) (*github.Avatar, error) {
	return &github.Avatar{ContentType: "image/png", Data: []byte("sample")}, nil
}

// FetchAvatar gives the URL the picture.
func (samplePictures) FetchAvatar(context.Context, string) (*github.Avatar, error) {
	return &github.Avatar{ContentType: "image/png", Data: []byte("sample")}, nil
}

func TestSamplesRunTheAppOffline(t *testing.T) {
	t.Parallel()

	gh, tokens := &sampleGitHub{}, githubtest.NewTokens()

	opts := testOptions(t)
	opts.Samples = &Samples{Inbox: gh, Tokens: tokens, Pictures: samplePictures{}}
	c := bootstrap(t, opts)

	_, err := c.Inbox.Refresh(t.Context())
	require.ErrorIs(t, err, errSampleGitHub, "the inbox reads the samples' GitHub")
	assert.Positive(t, gh.count())
	assert.Positive(t, tokens.Loans(), "with the samples' own token")

	got, err := c.Avatars.Pictures(t.Context(), []string{"octo-user"})
	require.NoError(t, err)
	assert.Equal(t, "data:image/png;base64,c2FtcGxl", got["octo-user"], "the pictures are the samples'")

	_, err = c.client.FetchRateLimits(t.Context(), github.NewToken(githubtest.Token))
	require.ErrorIs(t, err, github.ErrOffline, "and the client every other service shares sends nothing")
}

func TestWithoutSamplesTheAppReadsGitHub(t *testing.T) {
	t.Parallel()

	c := bootstrap(t, testOptions(t))

	inboxGitHub, tokens, pictures := githubSources(Options{}, c.client, c.tokens)
	assert.Same(t, c.client, inboxGitHub)
	assert.Same(t, c.tokens, tokens)
	assert.Same(t, c.client, pictures)
	assert.Nil(t, c.client.HTTP.Transport, "the shared client keeps its own transport")
}
