package github_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
)

// The query of a secret scanning read that names the generic types, as GitHub is sent it.
const genericQuery = "hide_secret=true&per_page=100&state=open&secret_type=password,generic_api_key,generic_high_entropy_secret"

// secretTypesOf returns the secret types a read's raw query names, none for GitHub's
// default list.
func secretTypesOf(t *testing.T, rawQuery string) []string {
	t.Helper()

	values, err := url.ParseQuery(rawQuery)
	require.NoError(t, err)

	if values.Get("secret_type") == "" {
		return nil
	}

	return strings.Split(values.Get("secret_type"), ",")
}

// genericAnswerOf returns the alerts of githubtest.GenericSecretScanningAnswer whose secret
// type is one of types, as GitHub lists them.
func genericAnswerOf(t *testing.T, types ...string) string {
	t.Helper()

	var all []map[string]any
	require.NoError(t, json.Unmarshal(githubtest.GenericSecretScanningAnswer(), &all))

	kept := []map[string]any{}

	for _, alert := range all {
		for _, typ := range types {
			if alert["secret_type"] == typ {
				kept = append(kept, alert)
			}
		}
	}

	out, err := json.Marshal(kept)
	require.NoError(t, err)

	return string(out)
}

// numbersOf returns the numbers of a list's alerts, in order.
func numbersOf(list *github.AlertList[github.SecretScanningAlert]) []int {
	out := make([]int, 0, len(list.Alerts))
	for _, a := range list.Alerts {
		out = append(out, a.Number)
	}

	return out
}

func TestGenericSecretTypes(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"password", "generic_api_key", "generic_high_entropy_secret"}, github.GenericSecretTypes())
}

func TestGenericSecretsAreOneReadOfTheirOwnThatCostsNothingWhileNothingChanged(t *testing.T) {
	t.Parallel()

	client, fake, rates := securityClient(t, func(w http.ResponseWriter, r *http.Request, _ string) {
		if r.Header.Get("If-None-Match") == scanWeakETag {
			answerWith(w, http.StatusNotModified, "", map[string]string{"ETag": scanStrongETag})

			return
		}

		answerWith(w, http.StatusOK, string(githubtest.GenericSecretScanningAnswer()), map[string]string{"ETag": scanWeakETag})
	})

	list, err := client.SecretScanningAlerts(t.Context(), tok(), exampleRepo(), "", github.GenericSecretTypes()...)
	require.NoError(t, err)
	assert.Equal(t, []int{5, 4}, numbersOf(list))
	assert.Equal(t, "password", list.Alerts[0].SecretType)
	assert.Equal(t, "unknown", list.Alerts[0].Validity)
	assert.Equal(t, scanWeakETag, list.ETag, "its own ETag, for its next read")

	_, err = client.SecretScanningAlerts(t.Context(), tok(), exampleRepo(), list.ETag, github.GenericSecretTypes()...)
	require.ErrorIs(t, err, github.ErrNotModified, "the caller keeps its last answer")

	_, reads := fake.sent()
	assert.Equal(t, []scanRequest{
		{path: "/repos/acme-org/example-repo/secret-scanning/alerts", query: genericQuery},
		{path: "/repos/acme-org/example-repo/secret-scanning/alerts", query: genericQuery, ifNoneMatch: scanWeakETag},
	}, reads, "the types joined with commas, on the same read as the default list's, without the secret")

	assert.Equal(t, []spend{
		{resource: "core", spent: 1, purpose: github.PurposeSecuritySecrets},
		{resource: "core", spent: 0, purpose: github.PurposeSecuritySecrets},
	}, rates.all(), "a 200 costs a point, a 304 nothing, both for the secrets' purpose")
}

func TestARefusedListOfTypesIsReadOneTypeAtATimeAndMerged(t *testing.T) {
	t.Parallel()

	client, fake, _ := securityClient(t, func(w http.ResponseWriter, r *http.Request, _ string) {
		types := secretTypesOf(t, r.URL.RawQuery)

		switch {
		case len(types) > 1:
			answerWith(w, http.StatusUnprocessableEntity, `{"message": "Validation Failed"}`, nil)
		case types[0] == "password":
			// GitHub lists the high-entropy string under the password too, which the merge
			// keeps once.
			answerWith(w, http.StatusOK, genericAnswerOf(t, "generic_high_entropy_secret", "password"),
				map[string]string{"ETag": `W/"password"`})
		default:
			answerWith(w, http.StatusOK, genericAnswerOf(t, types[0]), nil)
		}
	})

	list, err := client.SecretScanningAlerts(t.Context(), tok(), exampleRepo(), scanWeakETag, github.GenericSecretTypes()...)
	require.NoError(t, err)
	assert.Equal(t, []int{5, 4}, numbersOf(list), "each alert once, newest first")
	assert.Empty(t, list.ETag, "a merge of several reads has no one ETag to send back")
	assert.False(t, list.Truncated)

	_, reads := fake.sent()
	require.Len(t, reads, 4, "the joined list, then each type")
	assert.Equal(t, scanWeakETag, reads[0].ifNoneMatch, "the joined list is conditional")

	for i, typ := range github.GenericSecretTypes() {
		assert.Equal(t, "hide_secret=true&per_page=100&state=open&secret_type="+typ, reads[i+1].query)
		assert.Empty(t, reads[i+1].ifNoneMatch, "a type read on its own has no ETag of its own")
	}
}

func TestATypeReadOnItsOwnThatFailsFailsTheRead(t *testing.T) {
	t.Parallel()

	client, fake, _ := securityClient(t, func(w http.ResponseWriter, r *http.Request, _ string) {
		types := secretTypesOf(t, r.URL.RawQuery)

		switch {
		case len(types) > 1:
			answerWith(w, http.StatusBadRequest, `{"message": "Invalid secret_type"}`, nil)
		case types[0] == "generic_api_key":
			answerWith(w, http.StatusServiceUnavailable, `{"message": "Service unavailable"}`, nil)
		default:
			answerWith(w, http.StatusOK, genericAnswerOf(t, types[0]), nil)
		}
	})

	list, err := client.SecretScanningAlerts(t.Context(), tok(), exampleRepo(), "", github.GenericSecretTypes()...)
	require.ErrorIs(t, err, github.ErrUnexpectedStatus)
	assert.Nil(t, list, "never part of the types taken for all of them")
	assert.Equal(t, 3, fake.calls.Len(), "nothing is read past the read that failed")
}

func TestAListOfTypesGitHubHidesOrHasOffIsNeverReadTypeByType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		body    string
		headers map[string]string
		want    error
	}{
		{name: "hidden", status: http.StatusNotFound, body: githubtest.RepositoryNotFound, want: github.ErrAlertsRefused},
		{name: "refused", status: http.StatusForbidden, body: githubtest.AlertsNotAccessible, want: github.ErrAlertsRefused},
		{name: "off", status: http.StatusNotFound, body: githubtest.SecretScanningDisabled, want: github.ErrAlertsDisabled},
		{
			name: "a scope", status: http.StatusForbidden, body: githubtest.AlertsNotAccessible,
			headers: map[string]string{"X-OAuth-Scopes": "read:org", "X-Accepted-OAuth-Scopes": "repo"},
			want:    github.ErrScopeRefused,
		},
		{
			name: "a rate limit", status: http.StatusTooManyRequests, body: `{"message": "API rate limit exceeded"}`,
			want: github.ErrUnexpectedStatus,
		},
		{
			name: "a token GitHub refused", status: http.StatusUnauthorized, body: `{"message": "Bad credentials"}`,
			want: github.ErrUnexpectedStatus,
		},
		{
			name: "GitHub down", status: http.StatusServiceUnavailable, body: `{"message": "Service unavailable"}`,
			want: github.ErrUnexpectedStatus,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, fake, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
				answerWith(w, tt.status, tt.body, tt.headers)
			})

			_, err := client.SecretScanningAlerts(t.Context(), tok(), exampleRepo(), "", github.GenericSecretTypes()...)
			require.ErrorIs(t, err, tt.want)
			assert.Equal(t, 1, fake.calls.Len(), "only a refusal of the list itself is tried type by type")
		})
	}
}

func TestADefaultListGitHubRefusesIsNeverReadTypeByType(t *testing.T) {
	t.Parallel()

	client, fake, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
		answerWith(w, http.StatusUnprocessableEntity, `{"message": "Validation Failed"}`, nil)
	})

	for _, types := range [][]string{nil, {"password"}} {
		_, err := client.SecretScanningAlerts(t.Context(), tok(), exampleRepo(), "", types...)
		require.ErrorIs(t, err, github.ErrUnexpectedStatus, fmt.Sprint(types))
	}

	assert.Equal(t, 2, fake.calls.Len(), "a read that names one type, or none, has nothing to split")
}

func TestGenericSecretsNeverKeepTheSecret(t *testing.T) {
	t.Parallel()

	answer := string(githubtest.GenericSecretScanningAnswer())
	require.Equal(t, 1, strings.Count(answer, `"secret": "`+githubtest.LeakedSecret+`"`), "the answer holds the secret")

	for _, refuse := range []bool{false, true} {
		client, _, _ := securityClient(t, func(w http.ResponseWriter, r *http.Request, _ string) {
			types := secretTypesOf(t, r.URL.RawQuery)
			if refuse && len(types) > 1 {
				answerWith(w, http.StatusUnprocessableEntity, `{"message": "Validation Failed"}`, nil)

				return
			}

			answerWith(w, http.StatusOK, answer, nil)
		})

		list, err := client.SecretScanningAlerts(t.Context(), tok(), exampleRepo(), "", github.GenericSecretTypes()...)
		require.NoError(t, err)
		require.Len(t, list.Alerts, 2)

		encoded, err := json.Marshal(list) //nolint:musttag // the fields' own names, as a caller storing it would write them
		require.NoError(t, err)

		for _, kept := range []string{fmt.Sprintf("%#v", list), fmt.Sprintf("%+v", list.Alerts), string(encoded)} {
			for _, part := range secretParts() {
				assert.NotContains(t, kept, part, "no part of the secret survives the read, merged or not")
			}
		}
	}
}
