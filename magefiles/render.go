//go:build mage

package main

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/devtools"
)

// The views measure:render times, as view= names them; all is both, the Security tab first.
const (
	renderSecurity = "security"
	renderInbox    = "inbox"
	renderAll      = "all"
)

const (
	// renderRuns is how many runs measure:render takes unless runs= says, and
	// renderMaxRuns the most it takes.
	renderRuns    = 5
	renderMaxRuns = 50

	// renderStepTimeout is how long one step of the probe may run in the page. The probe's
	// own waits, a minute or two each, stop a step sooner, saying what they waited for.
	renderStepTimeout = 5 * time.Minute

	// renderQuickTimeout is how long marking the page, or asking whether it has loaded
	// again, may take: a page that is loading may never answer.
	renderQuickTimeout = 3 * time.Second

	// renderSlack is how much longer than its step's timeout the target waits for the
	// inspector, whose answer ends at that timeout whatever the page does.
	renderSlack = 30 * time.Second
)

var (
	// errRenderView is returned for view= other than inbox, security, or all.
	errRenderView = errors.New("view= takes inbox, security, or all")

	// errRenderRuns is returned for runs= that is not a whole number from 1 to renderMaxRuns.
	errRenderRuns = errors.New("runs= takes a whole number of runs from 1 to 50")

	// errRenderNoWindow is returned while the app's window has not opened.
	errRenderNoWindow = errors.New("the app's window has not opened yet: open it, then run magex measure:render again")

	// errRenderHidden is returned while the app's window is not on screen.
	errRenderHidden = errors.New("the app's window is not on screen, and a hidden window draws no frames to time: " +
		"bring it forward, keep it uncovered while this runs, and run magex measure:render again")

	// errRenderNoSecurity is returned when the Security tab is to be timed and the window
	// has none.
	errRenderNoSecurity = errors.New("the window has no Security tab to time: turn on Security alerts (beta) " +
		"in Settings → Labs, time a sandbox with sample alerts (magex app:fresh inbox=300 alerts=500, then data= " +
		"its folder), or time the inbox alone with view=inbox")

	// errRenderNotLoaded is returned when the page does not load again after a reload in
	// time.
	errRenderNotLoaded = errors.New("the page did not load again after the reload")

	// errRenderStopped is returned, with the probe's words, for a step the probe could not
	// finish.
	errRenderStopped = errors.New("the probe stopped")

	// errRenderMetric is returned for a number the probe measured that the report doesn't
	// name, which renderSteps and renderprobe.js disagree on.
	errRenderMetric = errors.New("the probe measured a number the report doesn't name")

	// errRenderNoAnswer is returned when the app does not answer before the target stops
	// waiting.
	errRenderNoAnswer = errors.New("the app did not answer")
)

// renderProbe is what measure:render runs in the window's page: an async function of a
// step's parameters, which takes the step and answers with what it measured.
//
//go:embed renderprobe.js
var renderProbe string

// Render times what you feel in the window of a running build from source, through its
// inspector, on the inbox and the Security tab: opening each, turning a list to another
// tab and back, typing in the toolbar's filter and clearing it, scrolling to the end, and
// the inbox's Refresh; on the Security tab also its first open after a reload, a change of
// order and back, unfolding its biggest repository, a change of lens and back, select mode
// on, a repository ticked, and off, unfolding a card by fix, and Check now. Each of the
// Security tab's steps runs in the lens it shows, but for select mode's and the two that
// unfold, which show their own lens first. It leaves the window as it
// found it: each step puts back the list, the order, the lens, the filter, and the card it
// changed. Each run
// reloads the page first, and the report prints each number's median over the runs, in
// milliseconds (_ms) or as a count, to a tenth.
//
// view= takes inbox, security, or all (the default); runs= the number of runs (5). data=
// names a sandbox's data folder, as for inspect:*, such as the one magex app:fresh
// inbox=300 alerts=500 opens on sample data, offline; without it, the target times your
// own app, whose Refresh and Check now read GitHub. Time the bundle (app:run, app:fresh),
// not app:dev, and keep its window in front and uncovered while the target runs: a hidden
// window draws no frames to time.
//
// An action is timed from just before it to the frame that has painted what it does. A
// scroll steps the page area (App's <main>, which every view shares) 150 px a frame from
// its top to its end; its _p50_ms, _p95_ms, and _max_ms are the gaps between the frames it
// drew, and _long_frames counts those over 50 ms, as for Check now and Refresh, whose
// frames are sampled from the click until the page is quiet again. Each number is
// render.<view>.<name>:
//
//	security.open_first_ms        the first open after the reload, from the inbox, its code loaded on the way
//	security.cards_open           the cards that open painted
//	security.nodes_open           the page's elements then, every view kept mounted included
//	security.open_ms              opening it again from the inbox
//	security.tab_ms               its list turning from Open to Snoozed
//	security.tab_back_ms          and back to Open
//	security.sort_ms              its order changing to Recent (Level, from Recent)
//	security.sort_back_ms         and back
//	security.filter_ms            severity:critical typed into the filter, to the narrowed list
//	security.filter_cards         the cards it leaves
//	security.filter_clear_ms      the filter cleared, to the whole list
//	security.scroll_ms            the scroll to the end
//	security.scroll_frames        the frames it drew
//	security.scroll_p50_ms        their gaps' median
//	security.scroll_p95_ms        95th percentile
//	security.scroll_max_ms        and longest
//	security.scroll_long_frames   the gaps over 50 ms
//	security.cards_end            the cards mounted at the end, any rendered on the way included
//	security.nodes_end            the page's elements then
//	security.unfold_repo_ms       unfolding the repository that has the most fixes, by repository
//	security.unfold_repo_fixes    the fixes it shows, each group's first
//	security.unfold_all_ms        its Show all
//	security.unfold_all_fixes     every fix it holds
//	security.lens_ms              the alerts turning to the other lens, to its first cards painted
//	security.lens_cards           the cards then drawn
//	security.lens_back_ms         and back
//	security.select_ms            Select turning select mode on, by repository, to the list marked
//	security.select_tick_ms       the first repository's box ticked, to the bulk bar painted
//	security.select_off_ms        Select turning it off again, every tick gone
//	security.unfold_ms            unfolding every row of the card by fix that has the most rows
//	security.unfold_rows          that card's rows
//	security.check_ms             Check now, to the sweep's end
//	security.check_p95_ms         the gaps' 95th percentile meanwhile
//	security.check_max_ms         the longest
//	security.check_long_frames    the gaps over 50 ms
//	inbox.open_ms                 opening it from the Security tab (Prompts without one)
//	inbox.rows_open               the cards it painted
//	inbox.nodes_open              the page's elements then
//	inbox.tab_ms                  its biggest list turning to its Snoozed tab
//	inbox.tab_back_ms             and back
//	inbox.filter_ms               is:issue typed into the filter, to the narrowed lists
//	inbox.filter_rows             the cards it leaves
//	inbox.filter_clear_ms         the filter cleared, to the whole inbox
//	inbox.scroll_ms … scroll_long_frames, as the Security tab's
//	inbox.rows_end                the cards mounted at the end
//	inbox.nodes_end               the page's elements then
//	inbox.refresh_ms              Refresh, to the refresh's end
//	inbox.refresh_p95_ms … refresh_long_frames, as Check now's
//
// The report starts with render.view and render.runs. It leaves out a number no run
// measured, as the inbox's tabs when no list has tabs to turn.
//
//	magex measure:render data=<the sandbox's folder>
//	magex measure:render view=security runs=3
func (Measure) Render() error {
	if runtime.GOOS != goosMacOS {
		return errNeedsMacOS
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return hostRunner().measureRender(ctx, appdata.Resolve, pageTiming())
}

// measureRender does Measure.Render's work once it knows it is on macOS: it reads the
// target's arguments, finds the app's inspector as inspect:* does, by data= or with
// resolve, checks that its window shows, times each run, telling the runner's errors
// which, and prints the report.
func (r runner) measureRender(ctx context.Context, resolve func() (appdata.Paths, error), timing renderTiming) error {
	opts, err := r.readRenderOptions()
	if err != nil {
		return err
	}

	socket, err := r.inspectSocket(resolve)
	if err != nil {
		return err
	}

	page := renderPage{socket: socket, timing: timing}

	if err = page.checkWindow(ctx); err != nil {
		return err
	}

	runs := make([]map[string]float64, 0, opts.runs)

	for i := range opts.runs {
		_, _ = fmt.Fprintf(r.stderr, "Timing the window, run %d of %d…\n", i+1, opts.runs)

		run, runErr := page.measureRun(ctx, opts.views)
		if runErr != nil {
			return fmt.Errorf("measure the window, run %d of %d: %w", i+1, opts.runs, runErr)
		}

		runs = append(runs, run)
	}

	return r.printLines(renderLines(opts, runs))
}

// renderOptions are measure:render's arguments: the view= it was given, the views a run
// times, in order, and how many runs it takes.
type renderOptions struct {
	view  string
	views []string
	runs  int
}

// readRenderOptions reads measure:render's arguments: view= (all) and runs= (5).
func (r runner) readRenderOptions() (renderOptions, error) {
	opts := renderOptions{view: cmp.Or(r.mageArg("view"), renderAll), runs: renderRuns}

	switch opts.view {
	case renderAll:
		opts.views = []string{renderSecurity, renderInbox}
	case renderSecurity, renderInbox:
		opts.views = []string{opts.view}
	default:
		return renderOptions{}, fmt.Errorf("%w, not %q", errRenderView, opts.view)
	}

	if text := r.mageArg("runs"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 || n > renderMaxRuns {
			return renderOptions{}, fmt.Errorf("%w, not %q", errRenderRuns, text)
		}

		opts.runs = n
	}

	return opts, nil
}

// renderStep is one step of the probe that measures, by the name the probe knows it: what
// it times, in words for an error, and the metrics it answers with, in the order the report
// prints them.
type renderStep struct {
	name    string
	what    string
	metrics []string
}

// renderSteps are the steps a run takes on view, in order. The Security tab's first open
// comes first, on the page the run's reload loaded, and its Check now last; the inbox
// opens from the Security tab, and its Refresh comes last.
func renderSteps(view string) []renderStep {
	scroll := []string{
		"scroll_ms", "scroll_frames", "scroll_p50_ms", "scroll_p95_ms", "scroll_max_ms", "scroll_long_frames",
	}

	switch view {
	case renderSecurity:
		return []renderStep{
			{name: "security.first", what: "the Security tab's first open", metrics: []string{"open_first_ms", "cards_open", "nodes_open"}},
			{name: "security.open", what: "the Security tab's open", metrics: []string{"open_ms"}},
			{name: "security.tabs", what: "the Security tab's lists", metrics: []string{"tab_ms", "tab_back_ms"}},
			{name: "security.sort", what: "the Security tab's order", metrics: []string{"sort_ms", "sort_back_ms"}},
			{name: "security.filter", what: "the Security tab's filter", metrics: []string{"filter_ms", "filter_cards", "filter_clear_ms"}},
			{name: "security.scroll", what: "the Security tab's scroll", metrics: append(scroll, "cards_end", "nodes_end")},
			{
				name: "security.unfold_repo", what: "the Security tab's biggest repository",
				metrics: []string{"unfold_repo_ms", "unfold_repo_fixes", "unfold_all_ms", "unfold_all_fixes"},
			},
			{name: "security.lens", what: "the Security tab's lens", metrics: []string{"lens_ms", "lens_cards", "lens_back_ms"}},
			{
				name: "security.select", what: "the Security tab's select mode",
				metrics: []string{"select_ms", "select_tick_ms", "select_off_ms"},
			},
			{name: "security.unfold", what: "the Security tab's biggest card", metrics: []string{"unfold_ms", "unfold_rows"}},
			{
				name: "security.check", what: "the Security tab's Check now",
				metrics: []string{"check_ms", "check_p95_ms", "check_max_ms", "check_long_frames"},
			},
		}
	case renderInbox:
		return []renderStep{
			{name: "inbox.open", what: "the inbox's open", metrics: []string{"open_ms", "rows_open", "nodes_open"}},
			{name: "inbox.tabs", what: "the inbox's lists", metrics: []string{"tab_ms", "tab_back_ms"}},
			{name: "inbox.filter", what: "the inbox's filter", metrics: []string{"filter_ms", "filter_rows", "filter_clear_ms"}},
			{name: "inbox.scroll", what: "the inbox's scroll", metrics: append(scroll, "rows_end", "nodes_end")},
			{
				name: "inbox.refresh", what: "the inbox's Refresh",
				metrics: []string{"refresh_ms", "refresh_p95_ms", "refresh_max_ms", "refresh_long_frames"},
			},
		}
	default:
		return nil
	}
}

// renderTiming is how the target waits for the page to load again after a reload: it asks
// every poll, for loadWithin at most.
type renderTiming struct {
	poll       time.Duration
	loadWithin time.Duration
}

// pageTiming is the timing measure:render waits with: a quarter of a second between asks,
// a minute and a half in all.
func pageTiming() renderTiming {
	return renderTiming{poll: 250 * time.Millisecond, loadWithin: 90 * time.Second}
}

// renderPage is the window's page of the app measure:render times, which it reaches
// through the inspector listening at socket.
type renderPage struct {
	socket string
	timing renderTiming
}

// renderParams are what the probe is called with: the step, and for settle, the views the
// run times.
type renderParams struct {
	Step     string `json:"step"`
	Security bool   `json:"security,omitempty"`
	Inbox    bool   `json:"inbox,omitempty"`
}

// probeAnswer is what a step of the probe answers: a measuring step's metrics; ready's
// whether the page has loaded again, or what it waits for; settle's whether the window has
// the Security tab; or why the step stopped.
type probeAnswer struct {
	Metrics  map[string]float64 `json:"metrics"`
	Ready    bool               `json:"ready"`
	Waiting  string             `json:"waiting"`
	Security bool               `json:"security"`
	Failed   string             `json:"failed"`
}

// ask asks the inspector for req and returns the value its answer carries.
func (p renderPage) ask(ctx context.Context, req devtools.Request) (json.RawMessage, error) {
	var value json.RawMessage

	err := devtools.Ask(ctx, p.socket, req, func(line devtools.Line) error {
		value = line.Value

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("inspect: %w", err)
	}

	// Ask ends without an error when ctx does.
	if err = ctx.Err(); err != nil {
		return nil, fmt.Errorf("%w: %w", errRenderNoAnswer, err)
	}

	return value, nil
}

// checkWindow fails unless the app's window is open and on screen: every step times
// frames, which a hidden window doesn't draw.
func (p renderPage) checkWindow(ctx context.Context) error {
	value, err := p.ask(ctx, devtools.Request{Command: "status"})
	if err != nil {
		return err
	}

	var status devtools.Status
	if err = json.Unmarshal(value, &status); err != nil {
		return fmt.Errorf("read the app's status: %w", err)
	}

	switch {
	case !status.Window.Open:
		return errRenderNoWindow
	case !status.Window.Visible:
		return errRenderHidden
	default:
		return nil
	}
}

// probe runs the probe's step params names in the page, for timeout at most, and returns
// its answer, or why it stopped.
func (p renderPage) probe(ctx context.Context, params renderParams, timeout time.Duration) (probeAnswer, error) {
	data, err := json.Marshal(params)
	if err != nil {
		return probeAnswer{}, fmt.Errorf("encode the probe's step: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, timeout+renderSlack)
	defer cancel()

	value, err := p.ask(ctx, devtools.Request{Command: "js", Args: map[string]string{
		"code":    "(" + renderProbe + ")(" + string(data) + ")",
		"timeout": strconv.Itoa(int(timeout / time.Second)),
	}})
	if err != nil {
		return probeAnswer{}, err
	}

	var answer probeAnswer
	if err = json.Unmarshal(value, &answer); err != nil {
		return probeAnswer{}, fmt.Errorf("read the probe's answer: %w", err)
	}

	if answer.Failed != "" {
		return probeAnswer{}, fmt.Errorf("%w: %s", errRenderStopped, answer.Failed)
	}

	return answer, nil
}

// measureRun times one run: it reloads the page, waits for the page that loads to settle,
// then takes each view's steps, and returns what they measured, by view.metric.
func (p renderPage) measureRun(ctx context.Context, views []string) (map[string]float64, error) {
	if err := p.reload(ctx); err != nil {
		return nil, err
	}

	if err := p.settle(ctx, views); err != nil {
		return nil, err
	}

	got := map[string]float64{}

	for _, view := range views {
		for _, step := range renderSteps(view) {
			if err := p.measureStep(ctx, view, step, got); err != nil {
				return nil, fmt.Errorf("%s: %w", step.what, err)
			}
		}
	}

	return got, nil
}

// measureStep takes view's step and adds what it measured to got, as view.metric. It fails
// on a metric the step doesn't name.
func (p renderPage) measureStep(ctx context.Context, view string, step renderStep, got map[string]float64) error {
	answer, err := p.probe(ctx, renderParams{Step: step.name}, renderStepTimeout)
	if err != nil {
		return err
	}

	for name, value := range answer.Metrics {
		if !slices.Contains(step.metrics, name) {
			return fmt.Errorf("%w: %s", errRenderMetric, name)
		}

		got[view+"."+name] = value
	}

	return nil
}

// reload marks the page, reloads it, and waits until the page that loads in its place has
// drawn the window's views.
func (p renderPage) reload(ctx context.Context) error {
	if _, err := p.probe(ctx, renderParams{Step: "mark"}, renderQuickTimeout); err != nil {
		return fmt.Errorf("mark the page before reloading it: %w", err)
	}

	if _, err := p.ask(ctx, devtools.Request{Command: "reload"}); err != nil {
		return fmt.Errorf("reload the page: %w", err)
	}

	return p.awaitLoaded(ctx)
}

// awaitLoaded asks the page whether it has loaded again every poll until it has, or fails
// after loadWithin, saying what the page last waited for.
func (p renderPage) awaitLoaded(ctx context.Context) error {
	deadline := time.Now().Add(p.timing.loadWithin)

	for {
		loaded, waiting, err := p.loaded(ctx)

		switch {
		case err != nil:
			return err
		case loaded:
			return nil
		case time.Now().After(deadline):
			return fmt.Errorf("%w within %s: %s", errRenderNotLoaded, p.timing.loadWithin, waiting)
		}

		if err = sleepFor(ctx, p.timing.poll); err != nil {
			return err
		}
	}
}

// loaded asks the page whether it has loaded again, and if not, what it waits for. A page
// that is loading may not answer, or may answer an error, which is waiting too; an app
// that stops answering at all is an error.
func (p renderPage) loaded(ctx context.Context) (bool, string, error) {
	answer, err := p.probe(ctx, renderParams{Step: "ready"}, renderQuickTimeout)

	switch {
	case errors.Is(err, devtools.ErrInspector):
		return false, err.Error(), nil
	case err != nil:
		return false, "", err
	default:
		return answer.Ready, answer.Waiting, nil
	}
}

// settle waits in the page until it has gone quiet after loading, the inbox's cards drawn
// when the run times the inbox, and fails when the run times the Security tab and the
// window has none.
func (p renderPage) settle(ctx context.Context, views []string) error {
	params := renderParams{
		Step:     "settle",
		Security: slices.Contains(views, renderSecurity),
		Inbox:    slices.Contains(views, renderInbox),
	}

	answer, err := p.probe(ctx, params, renderStepTimeout)
	if err != nil {
		return fmt.Errorf("wait for the page to settle: %w", err)
	}

	if params.Security && !answer.Security {
		return errRenderNoSecurity
	}

	return nil
}

// sleepFor waits d, or until ctx ends.
func sleepFor(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return fmt.Errorf("wait for the page: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}

// renderLines is the report of opts' runs, each a run's metrics by view.metric: the view
// and the number of runs, then each metric's median over the runs that measured it, in
// renderKeys' order. A metric no run measured is left out.
func renderLines(opts renderOptions, runs []map[string]float64) []string {
	lines := []string{"render.view=" + opts.view, "render.runs=" + strconv.Itoa(len(runs))}

	for _, key := range renderKeys(opts.views) {
		values := make([]float64, 0, len(runs))

		for _, run := range runs {
			if value, ok := run[key]; ok {
				values = append(values, value)
			}
		}

		if len(values) > 0 {
			lines = append(lines, "render."+key+"="+renderNumber(median(values)))
		}
	}

	return lines
}

// renderKeys are the metrics of views' steps, as view.metric, in order.
func renderKeys(views []string) []string {
	var keys []string

	for _, view := range views {
		for _, step := range renderSteps(view) {
			for _, name := range step.metrics {
				keys = append(keys, view+"."+name)
			}
		}
	}

	return keys
}

// median is the middle of values, or the mean of the two in the middle; values holds one
// at least.
func median(values []float64) float64 {
	sorted := slices.Sorted(slices.Values(values))
	mid := len(sorted) / 2

	if len(sorted)%2 == 1 {
		return sorted[mid]
	}

	return (sorted[mid-1] + sorted[mid]) / 2
}

// renderNumber is n as the report prints it: to a tenth, a whole number without a point.
func renderNumber(n float64) string {
	return strconv.FormatFloat(math.Round(n*10)/10, 'f', -1, 64)
}
