package endedtogether_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/endedtogether"
	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/sessions"
)

// fakeSessions answers what ended together and records the ends dismissed.
type fakeSessions struct {
	ended     []sessions.Session
	err       error
	dismissed []string
}

func (f *fakeSessions) EndedTogether(context.Context) ([]sessions.Session, error) {
	return f.ended, f.err
}

func (f *fakeSessions) Dismiss(_ context.Context, endedAt string) error {
	f.dismissed = append(f.dismissed, endedAt)

	return f.err
}

// fakeResumer records the IDs it was asked to resume, and resumes each.
type fakeResumer struct {
	asked [][]string
}

func (f *fakeResumer) ResumeMany(_ context.Context, ids []string) ([]launcher.ResumeOutcome, error) {
	f.asked = append(f.asked, ids)

	out := make([]launcher.ResumeOutcome, 0, len(ids))
	for _, id := range ids {
		out = append(out, launcher.ResumeOutcome{SessionID: id, State: launcher.ResumeResumed})
	}

	return out, nil
}

func TestTheServiceHandsEachCallOn(t *testing.T) {
	t.Parallel()

	ended := &fakeSessions{ended: []sessions.Session{{ID: "a"}, {ID: "b"}}}
	resumer := &fakeResumer{}
	svc := endedtogether.NewService(ended, resumer)

	got, err := svc.EndedTogether(t.Context())
	require.NoError(t, err)
	assert.Equal(t, ended.ended, got)

	require.NoError(t, svc.Dismiss(t.Context(), "2026-12-10T15:42:00Z"))
	assert.Equal(t, []string{"2026-12-10T15:42:00Z"}, ended.dismissed)

	outcomes, err := svc.ResumeMany(t.Context(), []string{"b", "a"})
	require.NoError(t, err)
	assert.Equal(t, [][]string{{"b", "a"}}, resumer.asked, "in the order ticked, once")
	assert.Len(t, outcomes, 2)

	ended.err = assert.AnError
	_, err = svc.EndedTogether(t.Context())
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorIs(t, svc.Dismiss(t.Context(), ""), assert.AnError)
}
