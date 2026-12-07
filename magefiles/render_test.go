//go:build mage

package main

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/devtools"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// evalCall is how the page calls the agent's run with an evaluation: its ID, then the code,
// quoted as JSON.
const evalCall = "window.__appDevtools.run("

// quickTiming waits for a reloaded page without pausing between asks, a few seconds in all.
func quickTiming() renderTiming {
	return renderTiming{poll: time.Millisecond, loadWithin: 5 * time.Second}
}

// visible is a window that has opened and shows.
func visible() devtools.WindowInfo {
	return devtools.WindowInfo{Open: true, Visible: true, Width: 1200, Height: 800}
}

// renderApp is a fake app for measure:render: an inspector whose window is as its status
// says, and whose page answers each step of the probe with what answer returns for the
// step's parameters, the rest of the agent's result message (`"ok":true,"value":{…}`), or
// nothing for no answer. It records each step asked for, and each reload, in order.
type renderApp struct {
	mu     sync.Mutex
	page   *devtools.Page
	answer func(params renderParams) string
	calls  []string
}

// openRenderApp starts a fake app's inspector in a fresh data directory, its window as
// window says, and returns the directory and the app.
func openRenderApp(t *testing.T, window devtools.WindowInfo, answer func(renderParams) string) (string, *renderApp) {
	t.Helper()

	app := &renderApp{page: devtools.NewPage(10, 10, 10, time.Now), answer: answer}
	app.page.Attach(app.exec)

	server := devtools.NewServer(devtools.Config{
		Logs:   devtools.NewFeed[devtools.LogEntry](1),
		Events: devtools.NewFeed[devtools.EventEntry](1),
		Page:   app.page,
		About:  func() devtools.About { return devtools.About{Version: "v1", Window: window} },
	})

	dir := testutil.SocketDir(t)
	ctx, cancel := context.WithCancel(t.Context())

	ln, err := devtools.Listen(ctx, devtools.SocketPath(dir))
	require.NoError(t, err)

	done := make(chan struct{})

	go func() {
		defer close(done)

		_ = server.Serve(ctx, ln)
	}()

	t.Cleanup(func() {
		cancel()
		<-done
	})

	return dir, app
}

// exec runs js in the fake page: a reload is recorded, and an evaluation of the probe is
// recorded by its step and answered from a goroutine of its own, as the window answers.
func (a *renderApp) exec(js string) {
	if js == "location.reload()" {
		a.record("reload")

		return
	}

	_, call, ok := strings.CutLast(js, evalCall)
	if !ok {
		return
	}

	id, quoted, _ := strings.Cut(strings.TrimSuffix(call, ")"), ", ")

	var code string

	_ = json.Unmarshal([]byte(quoted), &code)

	var params renderParams

	_ = json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(code, "("+renderProbe+")("), ")")), &params)

	a.record(params.Step)

	if rest := a.answer(params); rest != "" {
		go a.page.Receive(devtools.Prefix + `{"t":"result","id":` + id + `,` + rest + `}`)
	}
}

// record adds call to the calls.
func (a *renderApp) record(call string) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.calls = append(a.calls, call)
}

// called returns the calls so far.
func (a *renderApp) called() []string {
	a.mu.Lock()
	defer a.mu.Unlock()

	return slices.Clone(a.calls)
}

// gives is the rest of the agent's message for an evaluation that gave back value, JSON.
func gives(value string) string {
	return `"ok":true,"value":` + value
}

// metricsJSON is the probe's answer with metrics, each valued value, in order.
func metricsJSON(metrics []string, value float64) string {
	fields := make([]string, 0, len(metrics))

	for _, name := range metrics {
		fields = append(fields, strconv.Quote(name)+":"+strconv.FormatFloat(value, 'f', -1, 64))
	}

	return `{"metrics":{` + strings.Join(fields, ",") + `}}`
}

// stepNamed is the measuring step named name, of either view.
func stepNamed(name string) (renderStep, bool) {
	for _, step := range slices.Concat(renderSteps(renderSecurity), renderSteps(renderInbox)) {
		if step.name == name {
			return step, true
		}
	}

	return renderStep{}, false
}

// loadedPage answers the probe as a page that loads at once and holds both views does, and
// measures each metric of a step's nth call value(n), n counting from 1; over each step it
// may stand what an answer in over returns, unless that is "".
func loadedPage(value func(n int) float64, over func(params renderParams, n int) string) func(renderParams) string {
	var mu sync.Mutex

	calls := map[string]int{}

	return func(params renderParams) string {
		mu.Lock()
		calls[params.Step]++
		n := calls[params.Step]
		mu.Unlock()

		if over != nil {
			if answer := over(params, n); answer != "" {
				return answer
			}
		}

		switch params.Step {
		case "mark":
			return gives(`{}`)
		case "ready":
			return gives(`{"ready":true}`)
		case "settle":
			return gives(`{"security":true}`)
		}

		step, ok := stepNamed(params.Step)
		if !ok {
			return gives(`{"failed":"the probe has no step"}`)
		}

		return gives(metricsJSON(step.metrics, value(n)))
	}
}

// byRun measures 100 on the first run, 300 on the second, and 200 on the third.
func byRun(n int) float64 {
	return []float64{100, 300, 200}[(n-1)%3]
}

// runCalls are the calls of one run of views: the page marked, reloaded, asked whether it
// has loaded, and settled, then each step.
func runCalls(views ...string) []string {
	calls := []string{"mark", "reload", "ready", "settle"}

	for _, view := range views {
		for _, step := range renderSteps(view) {
			calls = append(calls, step.name)
		}
	}

	return calls
}

// always answers every call of step with answer, and leaves the other steps to the page.
func always(step, answer string) func(renderParams, int) string {
	return func(params renderParams, _ int) string {
		if params.Step != step {
			return ""
		}

		return answer
	}
}

// inTurn answers the first calls of step with answers, in turn, "" leaving one to the page,
// and leaves the later calls and the other steps to the page.
func inTurn(step string, answers ...string) func(renderParams, int) string {
	return func(params renderParams, n int) string {
		if params.Step != step || n > len(answers) {
			return ""
		}

		return answers[n-1]
	}
}

// timeRender runs measure:render with args on the fake app in dir, as its own data, and
// returns the rig, for what it printed, and the error.
func timeRender(t *testing.T, dir string, timing renderTiming, args ...string) (*rig, error) {
	t.Helper()

	g := newRig(t)
	withArgs(t, g, append([]string{"data=" + dir}, args...)...)

	return g, g.runner().measureRender(t.Context(), noResolve, timing)
}

func TestReadRenderOptions(t *testing.T) {
	t.Parallel()

	both := []string{renderSecurity, renderInbox}

	good := []struct {
		args []string
		want renderOptions
	}{
		{want: renderOptions{view: renderAll, views: both, runs: 5}},
		{args: []string{"view=all", "runs=1"}, want: renderOptions{view: renderAll, views: both, runs: 1}},
		{args: []string{"view=inbox"}, want: renderOptions{view: renderInbox, views: []string{renderInbox}, runs: 5}},
		{args: []string{"view=security", "runs=50"}, want: renderOptions{view: renderSecurity, views: []string{renderSecurity}, runs: 50}},
	}

	for _, tt := range good {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			t.Parallel()

			g := newRig(t)
			withArgs(t, g, tt.args...)

			got, err := g.runner().readRenderOptions()
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	bad := []struct {
		arg  string
		want error
	}{
		{arg: "view=both", want: errRenderView},
		{arg: "view=Inbox", want: errRenderView},
		{arg: "runs=0", want: errRenderRuns},
		{arg: "runs=51", want: errRenderRuns},
		{arg: "runs=-3", want: errRenderRuns},
		{arg: "runs=2.5", want: errRenderRuns},
		{arg: "runs=many", want: errRenderRuns},
	}

	for _, tt := range bad {
		t.Run(tt.arg, func(t *testing.T) {
			t.Parallel()

			g := newRig(t)
			withArgs(t, g, tt.arg)

			_, err := g.runner().readRenderOptions()
			require.ErrorIs(t, err, tt.want)
			assert.ErrorContains(t, err, strconv.Quote(strings.SplitN(tt.arg, "=", 2)[1]), "it names what it was given")
		})
	}
}

func TestMedian(t *testing.T) {
	t.Parallel()

	assert.InDelta(t, 7.0, median([]float64{7}), 1e-9)
	assert.InDelta(t, 200.0, median([]float64{100, 300, 200}), 1e-9, "the middle one, whatever the order")
	assert.InDelta(t, 250.0, median([]float64{300, 100, 400, 200}), 1e-9, "the mean of the two in the middle")
	assert.InDelta(t, 2.5, median([]float64{3, 2}), 1e-9)
}

func TestRenderNumber(t *testing.T) {
	t.Parallel()

	for value, want := range map[float64]string{
		812:     "812",
		812.34:  "812.3",
		812.35:  "812.4",
		0.04:    "0",
		41234:   "41234",
		16.66:   "16.7",
		1499.95: "1500",
	} {
		assert.Equal(t, want, renderNumber(value), "%v", value)
	}
}

func TestRenderKeysNameTheDocumentedMetrics(t *testing.T) {
	t.Parallel()

	// These names are measure:render's report, which a baseline is compared with: change
	// one only on purpose, with Measure.Render's doc comment and renderprobe.js.
	assert.Equal(t, []string{
		"security.open_first_ms", "security.cards_open", "security.nodes_open",
		"security.open_ms",
		"security.tab_ms", "security.tab_back_ms",
		"security.sort_ms", "security.sort_back_ms",
		"security.filter_ms", "security.filter_cards", "security.filter_clear_ms",
		"security.scroll_ms", "security.scroll_frames", "security.scroll_p50_ms", "security.scroll_p95_ms",
		"security.scroll_max_ms", "security.scroll_long_frames", "security.cards_end", "security.nodes_end",
		"security.unfold_repo_ms", "security.unfold_repo_fixes", "security.unfold_all_ms", "security.unfold_all_fixes",
		"security.lens_ms", "security.lens_cards", "security.lens_back_ms",
		"security.select_ms", "security.select_tick_ms", "security.select_off_ms",
		"security.unfold_ms", "security.unfold_rows",
		"security.check_ms", "security.check_p95_ms", "security.check_max_ms", "security.check_long_frames",
		"inbox.open_ms", "inbox.rows_open", "inbox.nodes_open",
		"inbox.tab_ms", "inbox.tab_back_ms",
		"inbox.filter_ms", "inbox.filter_rows", "inbox.filter_clear_ms",
		"inbox.scroll_ms", "inbox.scroll_frames", "inbox.scroll_p50_ms", "inbox.scroll_p95_ms",
		"inbox.scroll_max_ms", "inbox.scroll_long_frames", "inbox.rows_end", "inbox.nodes_end",
		"inbox.refresh_ms", "inbox.refresh_p95_ms", "inbox.refresh_max_ms", "inbox.refresh_long_frames",
	}, renderKeys([]string{renderSecurity, renderInbox}))

	assert.Empty(t, renderSteps("settings"))
}

func TestRenderProbe(t *testing.T) {
	t.Parallel()

	require.NotEmpty(t, renderProbe)
	assert.False(t, strings.HasPrefix(renderProbe, "#!"), "the probe is no script to run")

	// The probe is called as (probe)(params): an async function expression, once its
	// comment ends.
	var code []string

	for line := range strings.Lines(renderProbe) {
		if !strings.HasPrefix(line, "//") {
			code = append(code, line)
		}
	}

	require.NotEmpty(t, code)
	assert.Equal(t, "async (params) => {\n", code[0])
	assert.Equal(t, "}\n", code[len(code)-1])

	for _, step := range []string{"mark", "ready", "settle"} {
		assert.Contains(t, renderProbe, "'"+step+"': ", "the probe takes the step %s", step)
	}

	for _, view := range []string{renderSecurity, renderInbox} {
		for _, step := range renderSteps(view) {
			assert.Contains(t, renderProbe, "'"+step.name+"': ", "the probe takes the step %s", step.name)

			for _, name := range step.metrics {
				assert.Contains(t, renderProbe, name+": ", "the probe measures %s", name)
			}
		}
	}
}

// probeStep is the body of the probe's step name: from its key to the next step's, at the
// same indent, or to the end of the steps.
func probeStep(t *testing.T, name string) string {
	t.Helper()

	start := strings.Index(renderProbe, "\n    '"+name+"': ")
	require.GreaterOrEqual(t, start, 0, "the probe takes the step %s", name)

	body := renderProbe[start+1:]

	if end := strings.Index(body[1:], "\n    '"); end >= 0 {
		body = body[:end+1]
	}

	return body
}

func TestRenderProbePutsTheLensBack(t *testing.T) {
	t.Parallel()

	// A step that shows the Security tab in a lens of its own puts back the lens it found,
	// as each step puts back what it changed: measure:render must never leave the user's
	// lens changed.
	for _, step := range renderSteps(renderSecurity) {
		body := probeStep(t, step.name)

		if strings.Contains(body, "await inLens('") {
			assert.Contains(t, body, "await inLens(was)", "the step %s puts back the lens it found", step.name)
			assert.Contains(t, body, "const was = lens()", "the step %s reads the lens it found", step.name)
		}
	}
}

func TestRenderLines(t *testing.T) {
	t.Parallel()

	opts := renderOptions{view: renderSecurity, views: []string{renderSecurity}, runs: 3}
	runs := []map[string]float64{
		{"security.open_first_ms": 812.34, "security.cards_open": 500, "security.check_ms": 1000},
		{"security.open_first_ms": 790, "security.cards_open": 501, "security.check_ms": 3000},
		{"security.open_first_ms": 850.5, "security.cards_open": 500},
	}

	assert.Equal(t, []string{
		"render.view=security",
		"render.runs=3",
		"render.security.open_first_ms=812.3",
		"render.security.cards_open=500",
		"render.security.check_ms=2000",
	}, renderLines(opts, runs), "the median of the runs that measured each, in the steps' order, none for the rest")
}

func TestMeasureRenderPrintsTheMedians(t *testing.T) {
	t.Parallel()

	dir, app := openRenderApp(t, visible(), loadedPage(byRun, nil))

	g, err := timeRender(t, dir, quickTiming(), "runs=3")
	require.NoError(t, err)

	keys := renderKeys([]string{renderSecurity, renderInbox})
	want := make([]string, 0, 2+len(keys))
	want = append(want, "render.view=all", "render.runs=3")

	for _, key := range keys {
		want = append(want, "render."+key+"=200")
	}

	run := runCalls(renderSecurity, renderInbox)

	assert.Equal(t, strings.Join(want, "\n")+"\n", g.out.String(), "each number the median of 100, 300, and 200")
	assert.Equal(t, slices.Concat(run, run, run), app.called(),
		"each run reloads the page, then times the Security tab, then the inbox")
	assert.Equal(t, "Timing the window, run 1 of 3…\nTiming the window, run 2 of 3…\nTiming the window, run 3 of 3…\n",
		g.errs.String())
}

func TestMeasureRenderFindsTheUsersOwnApp(t *testing.T) {
	t.Parallel()

	dir, _ := openRenderApp(t, visible(), loadedPage(byRun, nil))
	g := newRig(t)
	withArgs(t, g, "runs=1", "view=inbox")

	require.NoError(t, g.runner().measureRender(t.Context(), func() (appdata.Paths, error) {
		return appdata.NewPaths(dir), nil
	}, quickTiming()))

	assert.Contains(t, g.out.String(), "render.inbox.refresh_ms=100\n")
}

func TestMeasureRenderWaitsForTheReload(t *testing.T) {
	t.Parallel()

	dir, app := openRenderApp(t, visible(), loadedPage(byRun, inTurn("ready",
		gives(`{"ready":false,"waiting":"the page has not begun loading again"}`),
		`"ok":false,"error":"TypeError: the page is half loaded"`,
		gives(`{"ready":false,"waiting":"the page is still loading"}`),
	)))

	g, err := timeRender(t, dir, quickTiming(), "runs=1", "view=security")
	require.NoError(t, err)

	assert.Equal(t, []string{"mark", "reload", "ready", "ready", "ready", "ready", "settle"}, app.called()[:7],
		"a page that is loading, or whose script fails while it does, is asked again")
	assert.Contains(t, g.out.String(), "render.security.open_first_ms=100\n")
}

func TestMeasureRenderTimesOneView(t *testing.T) {
	t.Parallel()

	for _, view := range []string{renderSecurity, renderInbox} {
		t.Run(view, func(t *testing.T) {
			t.Parallel()

			dir, app := openRenderApp(t, visible(), loadedPage(byRun, nil))

			g, err := timeRender(t, dir, quickTiming(), "runs=1", "view="+view)
			require.NoError(t, err)

			lines := strings.Split(strings.TrimSuffix(g.out.String(), "\n"), "\n")

			assert.Equal(t, runCalls(view), app.called())
			assert.Equal(t, []string{"render.view=" + view, "render.runs=1"}, lines[:2])
			assert.Len(t, lines, 2+len(renderKeys([]string{view})))

			for _, line := range lines[2:] {
				assert.True(t, strings.HasPrefix(line, "render."+view+"."), line)
			}
		})
	}
}

func TestMeasureRenderTimesTheInboxWithoutTheSecurityTab(t *testing.T) {
	t.Parallel()

	dir, _ := openRenderApp(t, visible(), loadedPage(byRun, always("settle", gives(`{"security":false}`))))

	g, err := timeRender(t, dir, quickTiming(), "runs=1", "view=inbox")
	require.NoError(t, err)

	assert.Contains(t, g.out.String(), "render.inbox.open_ms=100\n")
}

func TestMeasureRenderLeavesOutWhatThePageDidNotMeasure(t *testing.T) {
	t.Parallel()

	dir, _ := openRenderApp(t, visible(), loadedPage(byRun, always("inbox.tabs", gives(`{"metrics":{}}`))))

	g, err := timeRender(t, dir, quickTiming(), "runs=1", "view=inbox")
	require.NoError(t, err)

	assert.NotContains(t, g.out.String(), "render.inbox.tab_ms")
	assert.Contains(t, g.out.String(), "render.inbox.filter_ms=100\n")
}

// renderRefusal is a fake app measure:render refuses to time, or stops timing: its window,
// the arguments, what the page answers over a loaded page's answers, the error, the words
// it says, and how many calls the page saw first, 0 for any.
type renderRefusal struct {
	name   string
	window devtools.WindowInfo
	args   []string
	over   func(params renderParams, n int) string
	want   error
	says   []string
	calls  int
}

// refuses runs measure:render on tt's fake app and checks it stops as tt says, having
// printed no report.
func refuses(t *testing.T, tt renderRefusal) {
	t.Helper()

	dir, app := openRenderApp(t, tt.window, loadedPage(byRun, tt.over))

	timing := quickTiming()
	timing.loadWithin = 20 * time.Millisecond

	g, err := timeRender(t, dir, timing, tt.args...)
	require.Error(t, err)

	if tt.want != nil {
		require.ErrorIs(t, err, tt.want)
	}

	for _, words := range tt.says {
		require.ErrorContains(t, err, words)
	}

	if tt.calls > 0 {
		assert.Len(t, app.called(), tt.calls)
	}

	assert.Empty(t, g.out.String(), "no report half measured")
}

func TestMeasureRenderRefuses(t *testing.T) {
	t.Parallel()

	refusals := []renderRefusal{
		{
			name: "a window that is not on screen", window: devtools.WindowInfo{Open: true}, want: errRenderHidden,
			says: []string{"bring it forward"},
		},
		{name: "a window that has not opened", want: errRenderNoWindow},
		{
			name: "a window without the Security tab", window: visible(), want: errRenderNoSecurity, calls: 4,
			over: always("settle", gives(`{"security":false}`)),
			says: []string{"Settings → Labs", "view=inbox"},
		},
		{
			name: "a step the probe could not finish", window: visible(), want: errRenderStopped, args: []string{"runs=3"},
			over: inTurn("security.filter", "",
				gives(`{"failed":"the list did not narrow to “severity:critical” within 60 s"}`)),
			says: []string{
				"measure the window, run 2 of 3: the Security tab's filter: the probe stopped: " +
					"the list did not narrow to “severity:critical” within 60 s",
			},
		},
		{
			name: "a number the report doesn't name", window: visible(), want: errRenderMetric,
			over: always("inbox.scroll", gives(`{"metrics":{"scroll_ms":1,"jank":3}}`)),
			says: []string{"the inbox's scroll", "jank"},
		},
		{
			name: "a page that does not load again", window: visible(), want: errRenderNotLoaded,
			over: always("ready", gives(`{"ready":false,"waiting":"the window has not drawn its views yet"}`)),
			says: []string{"the window has not drawn its views yet"},
		},
		{
			name: "an answer the target can't read", window: visible(), over: always("mark", gives(`"marked"`)),
			says: []string{"mark the page before reloading it: read the probe's answer"},
		},
	}

	for _, tt := range refusals {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			refuses(t, tt)
		})
	}
}

func TestMeasureRenderAsksAHiddenWindowNothing(t *testing.T) {
	t.Parallel()

	dir, app := openRenderApp(t, devtools.WindowInfo{Open: true}, loadedPage(byRun, nil))

	_, err := timeRender(t, dir, quickTiming())
	require.ErrorIs(t, err, errRenderHidden)

	assert.Empty(t, app.called(), "nothing is reloaded or run in the page")
}

func TestMeasureRenderFindsNoApp(t *testing.T) {
	t.Parallel()

	t.Run("reads its arguments before it looks for the app", func(t *testing.T) {
		t.Parallel()

		g := newRig(t)
		withArgs(t, g, "view=everything")

		require.ErrorIs(t, g.runner().measureRender(t.Context(), noResolve, quickTiming()), errRenderView)
	})

	t.Run("says when no app runs on the data", func(t *testing.T) {
		t.Parallel()

		_, err := timeRender(t, testutil.SocketDir(t), quickTiming())
		require.ErrorIs(t, err, devtools.ErrNotRunning)
	})

	t.Run("says when it can't find the user's data", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, newRig(t).runner().measureRender(t.Context(), noResolve, quickTiming()), errNoResolve)
	})
}

func TestMeasureRenderNeedsMacOS(t *testing.T) {
	t.Parallel()

	skipOnMacOS(t)

	require.ErrorIs(t, Measure{}.Render(), errNeedsMacOS)
}
