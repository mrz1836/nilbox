package github

import (
	"errors"
	"net/http"

	"github.com/mrz1836/nilbox/internal/uierr"
)

// ErrOffline is what every request an offline client sends fails with (Offline): it never
// left the machine.
var ErrOffline = errors.New("the request was refused before it left: a run on sample data sends nothing")

// offlineMessage is what the user is told about a request an offline client refused.
const offlineMessage = "This run shows sample data, so it sends no request: not to GitHub, nor anywhere else."

// Offline returns an HTTP client that refuses every request before it leaves the machine,
// each with ErrOffline, for a Client whose run must reach no one: a build from source
// running on sample data (core.Options.Samples), whose items and pictures are made up, so
// no request about them, nor the user's token, may go to GitHub, its avatar host, its
// download hosts, or a status page.
func Offline() *http.Client {
	return &http.Client{Transport: refuseAll{}}
}

// refuseAll is the transport of an offline client: it sends nothing.
type refuseAll struct{}

// RoundTrip refuses req, closing its body, as a transport must even when it fails.
func (refuseAll) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		_ = req.Body.Close()
	}

	return nil, uierr.New(offlineMessage, ErrOffline)
}
