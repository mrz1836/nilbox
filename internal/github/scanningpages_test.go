package github_test

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
)

// pageOf is the page a scanning read's query asks for, 1 when it names none.
func pageOf(t *testing.T, rawQuery string) int {
	t.Helper()

	query, err := url.ParseQuery(rawQuery)
	if err != nil || query.Get("page") == "" {
		return 1
	}

	page, err := strconv.Atoi(query.Get("page"))
	assert.NoError(t, err)

	return page
}

// nextLink is a Link header naming url as the next page, and a last page after it.
func nextLink(url string) map[string]string {
	return map[string]string{"Link": "<" + url + ">; rel=\"next\", <" + url + "&last=1>; rel=\"last\"", "ETag": scanWeakETag}
}

func TestScanningReadsFollowEveryPage(t *testing.T) {
	t.Parallel()

	for _, kind := range scanningReads() {
		t.Run(kind.name, func(t *testing.T) {
			t.Parallel()

			client, fake, rates := securityClient(t, func(w http.ResponseWriter, r *http.Request, _ string) {
				page := pageOf(t, r.URL.RawQuery)
				if page == 3 {
					answerWith(w, http.StatusOK, string(kind.answer), map[string]string{"ETag": scanWeakETag})

					return
				}

				next := "http://" + r.Host + kind.path + "?" + kind.query + "&page=" + strconv.Itoa(page+1)
				answerWith(w, http.StatusOK, string(kind.answer), nextLink(next))
			})

			listed, etag, truncated, err := kind.read(t.Context(), client, exampleRepo(), scanStrongETag)
			require.NoError(t, err)
			assert.Equal(t, 6, listed, "every page's alerts")
			assert.False(t, truncated, "the last page names no next one")
			assert.Empty(t, etag, "a list of many pages has no one ETag: its first page unchanged says nothing of the rest")

			_, reads := fake.sent()
			assert.Equal(t, []scanRequest{
				{path: kind.path, query: kind.query, ifNoneMatch: scanStrongETag},
				{path: kind.path, query: kind.query + "&page=2"},
				{path: kind.path, query: kind.query + "&page=3"},
			}, reads, "the first page alone is sent with the last ETag, and every page keeps the list's own query")

			assert.Equal(t, 3, spentOn(rates, kind.purpose), "a point a page, for the read's own purpose")
		})
	}
}

func TestScanningReadsStopAtThePageCap(t *testing.T) {
	t.Parallel()

	for _, kind := range scanningReads() {
		t.Run(kind.name, func(t *testing.T) {
			t.Parallel()

			client, fake, _ := securityClient(t, func(w http.ResponseWriter, r *http.Request, _ string) {
				next := "http://" + r.Host + kind.path + "?" + kind.query + "&page=" + strconv.Itoa(pageOf(t, r.URL.RawQuery)+1)
				answerWith(w, http.StatusOK, string(kind.answer), nextLink(next))
			})

			listed, etag, truncated, err := kind.read(t.Context(), client, exampleRepo(), "")
			require.NoError(t, err)
			assert.Equal(t, 20, listed)
			assert.True(t, truncated, "GitHub lists more than ten pages")
			assert.Empty(t, etag)
			assert.Equal(t, 10, fake.calls.Count(kind.call), "never past ten pages")
		})
	}
}

func TestScanningReadsFollowOnlyTheListsOwnNextPage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string

		// next is the next page's link GitHub names, given the fake's host and the read.
		next func(host string, kind scanningRead) string

		// followed reports a link the read follows, to its own path.
		followed bool
	}{
		{
			name:     "GitHub's name for the list by the repository's ID",
			next:     func(host string, kind scanningRead) string { return byID(host, kind) + "?" + kind.query + "&page=2" },
			followed: true,
		},
		{
			name: "a page on another host",
			next: func(_ string, kind scanningRead) string {
				return "http://elsewhere.example" + kind.path + "?" + kind.query + "&page=2"
			},
		},
		{
			name: "a page over another scheme",
			next: func(host string, kind scanningRead) string {
				return "https://" + host + kind.path + "?" + kind.query + "&page=2"
			},
		},
		{
			name: "another repository's list",
			next: func(host string, kind scanningRead) string {
				return "http://" + host + "/repos/acme-org/other-repo/" + kind.call + "/alerts?" + kind.query + "&page=2"
			},
		},
		{
			name: "another list of the repository",
			next: func(host string, _ scanningRead) string {
				return "http://" + host + "/repos/acme-org/example-repo/dependabot/alerts?state=open&per_page=100&page=2"
			},
		},
		{
			name: "a page without the list's own query",
			next: func(host string, kind scanningRead) string { return "http://" + host + kind.path + "?page=2" },
		},
		{
			name: "a page of the closed alerts",
			next: func(host string, kind scanningRead) string {
				return "http://" + host + kind.path + "?" + kind.query + "&state=closed&page=2"
			},
		},
		{
			name: "a page with a user",
			next: func(host string, kind scanningRead) string {
				return "http://someone@" + host + kind.path + "?" + kind.query + "&page=2"
			},
		},
	}

	for _, tt := range tests {
		for _, kind := range scanningReads() {
			t.Run(tt.name+", "+kind.name, func(t *testing.T) {
				t.Parallel()

				client, fake, _ := securityClient(t, func(w http.ResponseWriter, r *http.Request, _ string) {
					if pageOf(t, r.URL.RawQuery) > 1 {
						answerWith(w, http.StatusOK, string(kind.answer), nil)

						return
					}

					answerWith(w, http.StatusOK, string(kind.answer), nextLink(tt.next(r.Host, kind)))
				})

				listed, etag, truncated, err := kind.read(t.Context(), client, exampleRepo(), "")
				require.NoError(t, err)
				assert.Empty(t, etag, "a list that names a next page has no one ETag")

				_, reads := fake.sent()
				assertFollowed(t, kind, tt.followed, listed, truncated, reads)
			})
		}
	}
}

// byID is the URL of kind's list on acme-org/example-repo by the repository's ID, as GitHub
// may name a next page.
func byID(host string, kind scanningRead) string {
	return "http://" + host + "/repositories/123456/" + kind.call + "/alerts"
}

func TestScanningReadsFailOnAPageThatFails(t *testing.T) {
	t.Parallel()

	for _, kind := range scanningReads() {
		t.Run(kind.name, func(t *testing.T) {
			t.Parallel()

			client, _, _ := securityClient(t, func(w http.ResponseWriter, r *http.Request, _ string) {
				if pageOf(t, r.URL.RawQuery) > 1 {
					answerWith(w, http.StatusBadGateway, "", nil)

					return
				}

				answerWith(w, http.StatusOK, string(kind.answer),
					nextLink("http://"+r.Host+kind.path+"?"+kind.query+"&page=2"))
			})

			_, _, _, err := kind.read(t.Context(), client, exampleRepo(), "")
			require.Error(t, err, "a list read in part is never taken for the whole of it")

			var statusErr *github.StatusError
			require.ErrorAs(t, err, &statusErr)
			assert.Equal(t, http.StatusBadGateway, statusErr.StatusCode)
		})
	}
}

// assertFollowed checks what a read of kind whose first page named a next page listed
// (listed alerts, truncated or not) and sent (reads): both pages when it followed the
// link, to the list's own path, and the first alone, cut, when it didn't.
func assertFollowed(t *testing.T, kind scanningRead, followed bool, listed int, truncated bool, reads []scanRequest) {
	t.Helper()

	if followed {
		assert.Equal(t, 4, listed)
		assert.False(t, truncated)
		require.Len(t, reads, 2)
		assert.Equal(t, scanRequest{path: kind.path, query: kind.query + "&page=2"}, reads[1],
			"the next page is read at the list's own path")

		return
	}

	assert.Equal(t, 2, listed, "the first page's alerts stand")
	assert.True(t, truncated, "a next page the read won't follow leaves the list cut, so nothing closes")
	assert.Len(t, reads, 1, "and is never asked for")
}
