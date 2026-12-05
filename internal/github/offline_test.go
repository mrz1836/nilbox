package github

import (
	"bytes"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/uierr"
)

func TestOfflineRefusesEveryRequest(t *testing.T) {
	t.Parallel()

	client := NewClient("test")
	client.HTTP = Offline()
	tok := NewToken(fakeToken)

	_, err := client.FetchRateLimits(t.Context(), tok)
	require.ErrorIs(t, err, ErrOffline, "an API call never leaves")
	assert.Equal(t, offlineMessage, uierr.Message(err), "the user is told the run is offline, not that GitHub is down")
	assert.NotContains(t, err.Error(), fakeToken)

	_, err = client.FetchInbox(t.Context(), tok)
	require.ErrorIs(t, err, ErrOffline)

	_, err = client.FetchAvatar(t.Context(), "https://"+DefaultAvatarHost+"/u/1?v=4")
	require.ErrorIs(t, err, ErrOffline, "nor does a picture's download")

	_, err = client.FetchLoginAvatar(t.Context(), "octo-user")
	require.ErrorIs(t, err, ErrOffline)

	_, err = client.FetchStatus(t.Context(), StatusRequest{Host: DefaultStatusHosts()[0], Path: "/api/v2/summary.json"})
	require.ErrorIs(t, err, ErrOffline, "nor a status page's read")

	_, err = client.DownloadAsset(t.Context(), "https://"+DefaultDownloadHosts()[0]+"/acme-org/tool/releases/a.zip",
		io.Discard, 1024)
	require.ErrorIs(t, err, ErrOffline, "nor a release's download")
}

func TestOfflineClosesTheBody(t *testing.T) {
	t.Parallel()

	body := &closeCounter{Reader: bytes.NewReader([]byte("{}"))}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, DefaultBaseURL+"/graphql", body)
	require.NoError(t, err)

	resp, err := Offline().Transport.RoundTrip(req) //nolint:bodyclose // refused: there is no response to close
	require.ErrorIs(t, err, ErrOffline)
	assert.Nil(t, resp)
	assert.Equal(t, 1, body.closed, "a transport closes the body even when it fails")
}

// closeCounter is a request body that counts its closes.
type closeCounter struct {
	io.Reader

	closed int
}

// Close counts the close.
func (c *closeCounter) Close() error {
	c.closed++

	return nil
}
