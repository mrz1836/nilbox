package devtools_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/devtools"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// The Security tab at scale, on the inspector's sample alerts (the curated set and the fleet
// beyond it, devtools.SampleSize): what building the view costs the app, as the window, the
// menu bar, and the sweep's tally each ask for it, and how large the view the window decodes
// is, in each lens (lens=repo, by repository, and lens=fix, by fix).
// docs/performance/security-tab.md records the numbers:
//
//	go test -run '^$' -bench 'BenchmarkSecurity' -benchmem -count 10 ./internal/devtools/

// benchSizes are the sizes the benchmarks run at: a large account's alerts, the one users
// reported the tab slow at, four times it, and the most the samples hold
// (devtools.MaxSampleAlerts).
func benchSizes() []int {
	return []int{500, 2000, devtools.MaxSampleAlerts}
}

// benchSecurity returns the Security tab of a fresh database with alerts sample alerts in,
// read with the Labs switch on, asking GitHub nothing.
func benchSecurity(b *testing.B, alerts int) *secalerts.Service {
	b.Helper()

	svc := secalerts.NewService(secalerts.Config{
		Pool: testutil.DB(b), GitHub: &ownGitHub{}, Repos: ownRepos{}, Settings: switchedOn{},
		Clock: testutil.NewClock(samplesNow()),
	})
	samples := devtools.NewSecuritySamples(svc, b.TempDir(), samplesNow)

	b.Cleanup(func() { _ = samples.Close() })

	st, err := samples.Set(b.Context(), true, devtools.SampleSize{Alerts: alerts})
	require.NoError(b, err)
	require.Equal(b, alerts, st.Open)

	return svc
}

// eachSize runs bench once per size, as a sub-benchmark named alerts=<n>.
func eachSize(b *testing.B, bench func(b *testing.B, svc *secalerts.Service)) {
	b.Helper()

	for _, n := range benchSizes() {
		b.Run(fmt.Sprintf("alerts=%d", n), func(b *testing.B) {
			bench(b, benchSecurity(b, n))
		})
	}
}

// eachLens runs bench once per lens and size, the tab shown through that lens, as a
// sub-benchmark named lens=<lens>/alerts=<n>.
func eachLens(b *testing.B, bench func(b *testing.B, svc *secalerts.Service)) {
	b.Helper()

	for _, lens := range secalerts.Lenses() {
		b.Run("lens="+string(lens), func(b *testing.B) {
			eachSize(b, func(b *testing.B, svc *secalerts.Service) {
				_, err := svc.SetLens(b.Context(), lens)
				require.NoError(b, err)

				bench(b, svc)
			})
		})
	}
}

// BenchmarkSecurityCards builds the view the window and the menu bar read, and reports the
// size of its JSON, which the window decodes, as bytes/view.
func BenchmarkSecurityCards(b *testing.B) {
	eachLens(b, func(b *testing.B, svc *secalerts.Service) {
		view, err := svc.Cards(b.Context())
		require.NoError(b, err)

		data, err := json.Marshal(view)
		require.NoError(b, err)

		b.ReportAllocs()

		for b.Loop() {
			if _, err = svc.Cards(b.Context()); err != nil {
				b.Fatal(err)
			}
		}

		b.ReportMetric(float64(len(data)), "bytes/view")
	})
}

// BenchmarkSecurityStatus reads the sweep's status, which counts the alerts open.
func BenchmarkSecurityStatus(b *testing.B) {
	eachLens(b, func(b *testing.B, svc *secalerts.Service) {
		b.ReportAllocs()

		for b.Loop() {
			if _, err := svc.Status(b.Context()); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkSecurityRelated reads the chips the inbox's cards show for the alerts their pull
// requests relate to.
func BenchmarkSecurityRelated(b *testing.B) {
	eachSize(b, func(b *testing.B, svc *secalerts.Service) {
		b.ReportAllocs()

		for b.Loop() {
			if _, err := svc.Related(b.Context()); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkSecurityUpdate is what one security:updated costs the app in all: the sweep's
// tally builds the view to count it, then the window reads the cards and the status, the
// menu bar the open cards by fix, and the inbox's cards their chips.
func BenchmarkSecurityUpdate(b *testing.B) {
	eachLens(b, func(b *testing.B, svc *secalerts.Service) {
		b.ReportAllocs()

		for b.Loop() {
			if err := securityUpdate(b.Context(), svc); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// benchInbox is the inbox over a fresh database, reading the full sample inbox
// (devtools.MaxInboxSamples items), refreshed until a refresh checks no more files: the
// inbox a sandbox on sample data shows once settled.
func benchInbox(b *testing.B) *inbox.Service {
	b.Helper()

	clock := testutil.NewClock(inboxStart())

	samples, err := devtools.NewInboxSamples(devtools.MaxInboxSamples, clock.Now)
	require.NoError(b, err)

	svc := inbox.NewService(inbox.Config{
		Pool: testutil.DB(b), Tokens: devtools.SampleTokens{}, Client: samples, Clock: clock,
	})

	for range 4 {
		_, err = svc.Refresh(b.Context())
		require.NoError(b, err)
	}

	return svc
}

// BenchmarkSampleInboxRefresh refreshes the full sample inbox against a GitHub that answers
// at once, so it times what the app itself does with 300 items: storing them and building
// the snapshot.
func BenchmarkSampleInboxRefresh(b *testing.B) {
	svc := benchInbox(b)

	b.ReportAllocs()

	for b.Loop() {
		if _, err := svc.Refresh(b.Context()); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkSampleInboxSnapshot reads the stored 300 items as the window and the menu bar do,
// and reports the size of its JSON, which the window decodes, as bytes/snapshot.
func BenchmarkSampleInboxSnapshot(b *testing.B) {
	svc := benchInbox(b)

	snap, err := svc.Snapshot(b.Context())
	require.NoError(b, err)

	data, err := json.Marshal(snap)
	require.NoError(b, err)

	b.ReportAllocs()

	for b.Loop() {
		if _, err = svc.Snapshot(b.Context()); err != nil {
			b.Fatal(err)
		}
	}

	b.ReportMetric(float64(len(data)), "bytes/snapshot")
}

// securityUpdate reads, through svc, what one security:updated has read: the sweep's tally
// and the window read the view, and the menu bar the open cards by fix.
func securityUpdate(ctx context.Context, svc *secalerts.Service) error {
	for range 2 {
		if _, err := svc.Cards(ctx); err != nil {
			return err
		}
	}

	if _, _, err := secalerts.OpenCards(ctx, svc); err != nil {
		return err
	}

	if _, err := svc.Status(ctx); err != nil {
		return err
	}

	_, err := svc.Related(ctx)

	return err
}

// BenchmarkSecurityRebuild changes the tab's order every round, the Recent and the Level
// order in turn, so each SetSortOrder writes it and builds the view afresh: what a change
// costs, where BenchmarkSecurityCards reads a view nothing changed.
func BenchmarkSecurityRebuild(b *testing.B) {
	eachLens(b, func(b *testing.B, svc *secalerts.Service) {
		orders := []secalerts.SortOrder{secalerts.SortRecent, secalerts.SortLevel}
		round := 0

		b.ReportAllocs()

		for b.Loop() {
			if _, err := svc.SetSortOrder(b.Context(), orders[round%len(orders)]); err != nil {
				b.Fatal(err)
			}

			round++
		}
	})
}
