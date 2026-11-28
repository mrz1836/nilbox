package notifyprefs_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/notifyprefs"
)

func TestKinds(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []notifyprefs.Kind{
		"review_requested", "assigned", "woke", "session_needs_you", "session_finished", "release_done",
		"release_published", "release_failed", "run_failed", "service_status", "budget_draining", "update_ready",
		"autopilot_alert", "autopilot_needs_you", "autopilot_finished", "autopilot_checks", "autopilot_problem",
		"security_secret", "security_critical", "security_high", "security_fixed",
	}, notifyprefs.Kinds())

	for _, kind := range notifyprefs.Kinds() {
		assert.True(t, kind.Valid(), kind)
	}

	assert.False(t, notifyprefs.Kind("mentions").Valid())
	assert.False(t, notifyprefs.Kind("").Valid())
}

func TestAutopilotKinds(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []notifyprefs.Kind{
		notifyprefs.KindAutopilotAlert, notifyprefs.KindAutopilotNeedsYou, notifyprefs.KindAutopilotFinished,
		notifyprefs.KindAutopilotChecks, notifyprefs.KindAutopilotProblem,
	}, notifyprefs.AutopilotKinds())

	for _, kind := range notifyprefs.Kinds() {
		assert.Equal(t, slices.Contains(notifyprefs.AutopilotKinds(), kind), kind.Autopilot(), kind)
	}

	for _, kind := range notifyprefs.AutopilotKinds() {
		assert.True(t, kind.DefaultOn(), "%s: Autopilot's banners start on", kind)
		assert.NotContains(t, notifyprefs.DecodeBannersOff("", ""), kind, "%s: on with nothing stored", kind)
	}
}

func TestAnAutopilotBannerTurnsOffAndOnAlone(t *testing.T) {
	t.Parallel()

	for _, kind := range notifyprefs.AutopilotKinds() {
		off, err := notifyprefs.SetBanner(nil, kind, false)
		require.NoError(t, err)
		assert.Equal(t, []notifyprefs.Kind{kind}, off)

		storedOff, storedOn := notifyprefs.EncodeBanners(off)
		assert.JSONEq(t, `["`+string(kind)+`"]`, storedOff, "it starts on, so it is listed off")
		assert.JSONEq(t, `["session_needs_you","session_finished","security_high","security_fixed"]`, storedOn)
		assert.Equal(t, off, notifyprefs.DecodeBannersOff(storedOff, storedOn))

		on, err := notifyprefs.SetBanner(off, kind, true)
		require.NoError(t, err)
		assert.Empty(t, on)
	}
}

// inOrder is kinds in the order of Kinds.
func inOrder(kinds ...notifyprefs.Kind) []notifyprefs.Kind {
	out := []notifyprefs.Kind{}

	for _, kind := range notifyprefs.Kinds() {
		if slices.Contains(kinds, kind) {
			out = append(out, kind)
		}
	}

	return out
}

// startOff are the kinds whose banners start off: the sessions', and the Security tab's new
// high alerts and fixes' alerts closed.
func startOff() []notifyprefs.Kind {
	return []notifyprefs.Kind{
		notifyprefs.KindSessionNeedsYou, notifyprefs.KindSessionFinished, notifyprefs.KindSecurityHigh,
		notifyprefs.KindSecurityFixed,
	}
}

func TestDecodeBannersOff(t *testing.T) {
	t.Parallel()

	off := func(kinds ...notifyprefs.Kind) []notifyprefs.Kind { return inOrder(append(startOff(), kinds...)...) }

	tests := []struct {
		name    string
		off, on string
		want    []notifyprefs.Kind
	}{
		{name: "nothing stored: the inbox's kinds are on, the sessions' off", want: off()},
		{name: "not JSON", off: "not json", on: "not json", want: off()},
		{name: "not a list", off: `{"woke":true}`, want: off()},
		{name: "empty lists", off: `[]`, on: `[]`, want: off()},
		{
			name: "known kinds in the order of Kinds, unknown ones dropped", off: `["woke","mentions","review_requested"]`,
			want: off(notifyprefs.KindReviewRequested, notifyprefs.KindWoke),
		},
		{
			name: "a session kind turned on", on: `["session_finished","mentions"]`,
			want: inOrder(notifyprefs.KindSessionNeedsYou, notifyprefs.KindSecurityHigh, notifyprefs.KindSecurityFixed),
		},
		{
			name: "each list counts only for the kinds that start its way", off: `["session_finished"]`, on: `["woke"]`,
			want: off(),
		},
		{
			name: "a release reaching GitHub turned off", off: `["release_done"]`,
			want: off(notifyprefs.KindReleaseDone),
		},
		{
			name: "the release workflow's kinds start on, and turn off", off: `["release_failed","release_published"]`,
			want: off(notifyprefs.KindReleasePublished, notifyprefs.KindReleaseFailed),
		},
		{
			name: "a failed run turned off", off: `["run_failed"]`,
			want: off(notifyprefs.KindRunFailed),
		},
		{
			name: "a new leaked secret turned off, a new high alert on", off: `["security_secret"]`,
			on: `["security_high"]`,
			want: inOrder(
				notifyprefs.KindSessionNeedsYou, notifyprefs.KindSessionFinished, notifyprefs.KindSecuritySecret,
				notifyprefs.KindSecurityFixed,
			),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, notifyprefs.DecodeBannersOff(tt.off, tt.on))
		})
	}
}

func TestDefaultOn(t *testing.T) {
	t.Parallel()

	for _, kind := range notifyprefs.Kinds() {
		assert.Equal(t, !slices.Contains(startOff(), kind), kind.DefaultOn(), kind)
	}

	assert.True(t, notifyprefs.KindSecuritySecret.DefaultOn(), "a new leaked secret starts on")
	assert.True(t, notifyprefs.KindSecurityCritical.DefaultOn(), "a new critical alert starts on")
	assert.False(t, notifyprefs.KindSecurityHigh.DefaultOn(), "a new high alert waits in the tab")
	assert.False(t, notifyprefs.KindSecurityFixed.DefaultOn(), "a fix's alert closed waits in the tab")
}

func TestSecurityKinds(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []notifyprefs.Kind{
		"security_secret", "security_critical", "security_high", "security_fixed",
	}, notifyprefs.SecurityKinds())

	for _, kind := range notifyprefs.Kinds() {
		assert.Equal(t, slices.Contains(notifyprefs.SecurityKinds(), kind), kind.Security(), kind)
		assert.False(t, kind.Security() && kind.Autopilot(), "%s is in one group alone", kind)
	}
}

func TestSetBanner(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		off  []notifyprefs.Kind
		kind notifyprefs.Kind
		on   bool
		want []notifyprefs.Kind
	}{
		{name: "turn one off", off: nil, kind: notifyprefs.KindWoke, on: false, want: []notifyprefs.Kind{notifyprefs.KindWoke}},
		{
			name: "turn another off, in the order of Kinds", off: []notifyprefs.Kind{notifyprefs.KindWoke},
			kind: notifyprefs.KindReviewRequested, on: false,
			want: []notifyprefs.Kind{notifyprefs.KindReviewRequested, notifyprefs.KindWoke},
		},
		{
			name: "turn one back on", off: []notifyprefs.Kind{notifyprefs.KindReviewRequested, notifyprefs.KindWoke},
			kind: notifyprefs.KindWoke, on: true, want: []notifyprefs.Kind{notifyprefs.KindReviewRequested},
		},
		{name: "on that was on", off: []notifyprefs.Kind{}, kind: notifyprefs.KindAssigned, on: true, want: []notifyprefs.Kind{}},
		{
			name: "off that was off", off: []notifyprefs.Kind{notifyprefs.KindAssigned}, kind: notifyprefs.KindAssigned,
			on: false, want: []notifyprefs.Kind{notifyprefs.KindAssigned},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := notifyprefs.SetBanner(tt.off, tt.kind, tt.on)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestSetBannerRejectsAnUnknownKind(t *testing.T) {
	t.Parallel()

	_, err := notifyprefs.SetBanner(nil, "mentions", true)
	require.ErrorIs(t, err, notifyprefs.ErrUnknownKind)
	assert.Contains(t, err.Error(), `"mentions"`)
}

func TestBannersRoundTrip(t *testing.T) {
	t.Parallel()

	storedOff, storedOn := notifyprefs.EncodeBanners([]notifyprefs.Kind{notifyprefs.KindReviewRequested})
	assert.JSONEq(t, `["review_requested"]`, storedOff)
	assert.JSONEq(t, `["session_needs_you","session_finished","security_high","security_fixed"]`, storedOn,
		"the kinds that start off are on: not listed off")

	storedOff, storedOn = notifyprefs.EncodeBanners(nil)
	assert.JSONEq(t, `[]`, storedOff)
	assert.JSONEq(t, `["session_needs_you","session_finished","security_high","security_fixed"]`, storedOn)

	storedOff, storedOn = notifyprefs.EncodeBanners(startOff())
	assert.JSONEq(t, `[]`, storedOff)
	assert.JSONEq(t, `[]`, storedOn, "the defaults store nothing")

	for _, off := range [][]notifyprefs.Kind{
		{},
		{notifyprefs.KindWoke},
		notifyprefs.Kinds(),
		{notifyprefs.KindSessionFinished},
		{notifyprefs.KindReleaseDone},
		{notifyprefs.KindRunFailed},
		{notifyprefs.KindSecuritySecret, notifyprefs.KindSecurityHigh},
	} {
		assert.Equal(t, off, notifyprefs.DecodeBannersOff(notifyprefs.EncodeBanners(off)))
	}
}
