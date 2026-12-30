package prompts

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template/parse"
	"unicode/utf16"

	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// allowedFuncs are the template functions a prompt may use, in the order help text
// lists them. Go's other built-ins (call, index, slice, html, js, urlquery) are refused.
func allowedFuncs() []string {
	return []string{
		"and", "or", "not", "eq", "ne", "lt", "le", "gt", "ge", "len", "printf", "print", "println", "shellquote",
	}
}

// funcHelp lists the functions a prompt may use, for error messages.
const funcHelp = "You can use and, or, not, eq, ne, lt, le, gt, ge, len, printf, and shellquote."

// parseErrorPattern matches Go's template parse errors: "template: prompt:3: message".
var parseErrorPattern = regexp.MustCompile(`^template: ` + templateName + `:(\d+): (.*)$`)

// execErrorPattern matches Go's template execution errors:
// `template: prompt:3:14: executing "prompt" at <gt .Title 3>: message`, where 14 is the
// 0-based byte offset within line 3.
var execErrorPattern = regexp.MustCompile(`template: ` + templateName + `:(\d+):(\d+): executing "[^"]*" at <.*?>: (.*)$`)

// checker collects the diagnostics for one prompt text.
type checker struct {
	body      string
	appliesTo AppliesTo
	known     map[string]Variable
	diags     []Diagnostic

	// alerts are the kinds of security alert a prompt for alerts covers: every kind when it
	// names none; none for any other prompt.
	alerts []AlertKind

	// reply checks a review reply's text (see ParseReply).
	reply bool

	// batch reports a text that uses .FixUnits (UsesFixUnits), a batch prompt's, whose
	// launch sets no one alert's values.
	batch bool

	// run reports a prompt for repositories whose text uses a failed run's variables
	// (UsesRun), which launches on failed workflow runs alone.
	run bool
}

// newChecker returns a checker for body, a prompt that applies to appliesTo, covering the
// kinds of alert kinds names when it is one for security alerts, or every kind when kinds
// names none this build knows.
func newChecker(body string, appliesTo AppliesTo, kinds []AlertKind) *checker {
	known := make(map[string]Variable)
	for _, v := range Variables() {
		known[v.Name] = v
	}

	c := &checker{body: body, appliesTo: appliesTo, known: known}

	if appliesTo == AppliesToAlert {
		if c.alerts = cleanAlertKinds(kinds); len(c.alerts) == 0 {
			c.alerts = AlertKinds()
		}
	}

	return c
}

// check runs every check and returns the template, or nil when there were errors.
func (c *checker) check() *Template {
	if !c.checkText() {
		return nil
	}

	tmpl, err := newTemplate().Parse(c.body)
	if err != nil {
		c.parseError(err)

		return nil
	}

	c.batch = c.appliesTo == AppliesToAlert && usesField(tmpl.Root, fixUnitsVar)
	c.run = c.appliesTo == AppliesToRepo && usesRun(tmpl.Root)
	c.walkList(tmpl.Root, true)
	c.checkDefinitions(tmpl)

	if !c.reply {
		c.checkStart(tmpl.Root)
	}

	if c.hasErrors() {
		return nil
	}

	t := &Template{tmpl: tmpl, reply: c.reply}
	c.trySamples(t)

	if c.hasErrors() {
		return nil
	}

	return t
}

// hasErrors reports whether any diagnostic is an error.
func (c *checker) hasErrors() bool {
	return slices.ContainsFunc(c.diags, func(d Diagnostic) bool { return d.Severity == SeverityError })
}

// addWhole records an error with the whole prompt.
func (c *checker) addWhole(message string) {
	c.add(Diagnostic{Severity: SeverityError, Message: message})
}

// add records d unless it is recorded already: filling in each sample variant can find
// the same problem again.
func (c *checker) add(d Diagnostic) {
	if !slices.Contains(c.diags, d) {
		c.diags = append(c.diags, d)
	}
}

// addAt records a problem with the text from byte offset start, length bytes long.
func (c *checker) addAt(severity Severity, start, length int, message string) {
	start = min(max(start, 0), len(c.body))
	end := min(start+max(length, 0), len(c.body))
	lineStart := strings.LastIndexByte(c.body[:start], '\n') + 1

	d := Diagnostic{
		Severity: severity,
		Line:     strings.Count(c.body[:start], "\n") + 1,
		Column:   utf16Len(c.body[lineStart:start]) + 1,
		Length:   utf16Len(c.body[start:end]),
		Message:  message,
	}

	c.add(d)
}

// addOnLine records a problem on a 1-based line, placed on the action found there by
// find, or on the line's first action, or on the whole line.
func (c *checker) addOnLine(line int, find func(action) bool, message string) {
	actions := scanActions(c.body)

	for _, pick := range []func(action) bool{find, func(action) bool { return true }} {
		for _, a := range actions {
			if c.lineOf(a.start) == line && pick(a) {
				c.addAt(SeverityError, a.start, a.end-a.start, message)

				return
			}
		}
	}

	start, end := c.lineSpan(line)
	c.addAt(SeverityError, start, end-start, message)
}

// lineOf returns the 1-based line holding byte offset pos.
func (c *checker) lineOf(pos int) int {
	return strings.Count(c.body[:min(pos, len(c.body))], "\n") + 1
}

// lineSpan returns the byte offsets where a 1-based line starts and ends.
func (c *checker) lineSpan(line int) (start, end int) {
	for range line - 1 {
		next := strings.IndexByte(c.body[start:], '\n')
		if next < 0 {
			return len(c.body), len(c.body)
		}

		start += next + 1
	}

	end = len(c.body)
	if next := strings.IndexByte(c.body[start:], '\n'); next >= 0 {
		end = start + next
	}

	return start, end
}

// parseError turns a Go template parse error into a diagnostic that says how to fix it.
func (c *checker) parseError(err error) {
	m := parseErrorPattern.FindStringSubmatch(err.Error())
	if m == nil {
		c.addWhole(uierr.Message(err))

		return
	}

	line, _ := strconv.Atoi(m[1]) // the pattern only matches digits
	msg := m[2]

	switch msg {
	case "unexpected EOF":
		c.unclosedBlock()
	case "unclosed action":
		c.unclosedAction(line)
	default:
		find, text := explainParseError(msg)
		c.addOnLine(line, find, text)
	}
}

// explainParseError rewrites a parse error message, and says which action on its line
// it is about.
func explainParseError(msg string) (find func(action) bool, text string) {
	keyword := func(kw string) func(action) bool { return func(a action) bool { return a.keyword == kw } }
	anything := func(action) bool { return true }

	switch {
	case strings.HasPrefix(msg, "unexpected {{end}}"):
		return keyword("end"), "This {{end}} has no {{if}} or {{with}} to close."
	case strings.HasPrefix(msg, "unexpected {{else}}"):
		return keyword("else"), "This {{else}} isn't inside an {{if}} or {{with}}."
	case strings.HasPrefix(msg, "missing value for "):
		kw := strings.TrimPrefix(msg, "missing value for ")

		return keyword(kw), fmt.Sprintf("{{%s}} needs something to test, such as {{%s .InWorktree}}.", kw, kw)
	case strings.HasPrefix(msg, "function "):
		name := strings.Trim(strings.TrimSuffix(strings.TrimPrefix(msg, "function "), " not defined"), `"`)

		return anything, fmt.Sprintf("%s isn't a function prompts can use. %s", name, funcHelp)
	case msg == "unterminated quoted string":
		return anything, "A quoted string is missing its closing quote."
	case msg == "unclosed comment":
		return keyword(keywordComment), "This comment is never closed: end it with */}}."
	default:
		return anything, textutil.Sentence(msg)
	}
}

// unclosedBlock reports the innermost {{if}}, {{with}}, or other block that is never
// closed with {{end}}.
func (c *checker) unclosedBlock() {
	var open []action

	for _, a := range scanActions(c.body) {
		switch {
		case blockKeywords()[a.keyword]:
			open = append(open, a)
		case a.keyword == "end" && len(open) > 0:
			open = open[:len(open)-1]
		}
	}

	if len(open) == 0 {
		c.addWhole("The prompt ends before an {{if}} or {{with}} is closed with {{end}}.")

		return
	}

	a := open[len(open)-1]
	c.addAt(SeverityError, a.start, a.end-a.start,
		fmt.Sprintf("This {{%s}} is never closed: add {{end}} where its text ends.", a.keyword))
}

// unclosedAction reports the {{ on a line that has no }}.
func (c *checker) unclosedAction(line int) {
	for _, a := range scanActions(c.body) {
		if !a.closed {
			c.addAt(SeverityError, a.start, 2, "This {{ is never closed with }}.")

			return
		}
	}

	c.addOnLine(line, func(action) bool { return true }, "An action is never closed with }}.")
}

// execError turns an error from filling in sample data into a diagnostic. hint names the
// sample, as in "for pull requests".
func (c *checker) execError(err error, hint string) {
	switch {
	case errors.Is(err, ErrEmptyPrompt):
		c.addWhole(fmt.Sprintf("The prompt is empty once filled in %s.", hint))

		return
	case errors.Is(err, ErrLeadingDash):
		c.addWhole(fmt.Sprintf(
			`Once filled in %s, the prompt starts with "-", which the agent would read as an option. Start it with a word.`,
			hint,
		))

		return
	case errors.Is(err, ErrPromptTooLong):
		c.addWhole("The prompt is longer than 64 KB once filled in.")

		return
	}

	m := execErrorPattern.FindStringSubmatch(err.Error())
	if m == nil {
		c.addWhole(uierr.Message(err))

		return
	}

	line, _ := strconv.Atoi(m[1]) // the pattern only matches digits
	col, _ := strconv.Atoi(m[2])
	start, _ := c.lineSpan(line)
	c.addAt(SeverityError, start+col, 0, textutil.Sentence(m[3]))
}

// trySamples fills the prompt in with sample data for everything it applies to, each in
// every session it can start in, and once more with the yes/no values flipped and the
// optional text empty, so errors in conditional text show up too.
func (c *checker) trySamples(t *Template) {
	sets := samplesFor(c.appliesTo, c.alerts)
	if c.run {
		sets = []sampleSet{{plural: "failed workflow runs", variants: sampleRunVariants()}}
	}

	for _, set := range sets {
		for _, data := range set.variants {
			if _, err := t.Execute(data); err != nil {
				c.execError(err, "for "+set.plural)
			}
		}
	}
}

// sampleSet is the sample data for one thing a prompt can launch on, and its name in the
// plural, as an error names it.
type sampleSet struct {
	plural   string
	variants []Data
}

// samplesFor returns the sample data for each thing a prompt that applies to appliesTo
// launches on: the sample repository alone for a prompt for repositories, a sample alert of
// each of alerts for a prompt for security alerts, and otherwise each kind of item it
// covers.
func samplesFor(appliesTo AppliesTo, alerts []AlertKind) []sampleSet {
	var out []sampleSet

	switch appliesTo {
	case AppliesToRepo:
		return []sampleSet{{plural: "repositories", variants: sampleRepoVariants()}}
	case AppliesToAlert:
		for _, kind := range alerts {
			out = append(out, sampleSet{plural: kind.Plural(), variants: sampleAlertVariants(kind)})
		}

		return out
	case AppliesToPR, AppliesToIssue, AppliesToAny:
	}

	for _, kind := range item.Kinds() {
		if appliesTo.Covers(kind) {
			out = append(out, sampleSet{plural: kind.Plural(), variants: sampleVariants(kind)})
		}
	}

	return out
}

// sampleVariants returns the sample data for kind in each session it can start in, both
// as is and with every yes/no flipped and the optional text empty.
func sampleVariants(kind item.Kind) []Data {
	flipped := Sample(kind)
	flipped.IsDraft, flipped.HasConflicts, flipped.OutsideContributor = flipped.IsPR, flipped.IsPR, true
	flipped.IsBot, flipped.Author, flipped.FullAccessOverride = true, "dependabot", true
	flipped.Routine, flipped.Trigger, flipped.Attempt, flipped.Unattended = "Fix checks", "Checks fail", 2, true

	if flipped.IsPR {
		flipped.Dependency, flipped.FromVersion, flipped.ToVersion, flipped.UpdateType = "golang.org/x/net", "0.30.0",
			"0.31.0", "minor"
		flipped.FailedChecks, flipped.Remote, flipped.HeadCommit, flipped.ReviewedCommit = "CodeQL / Analyze", "", "", ""
		flipped.IsFork, flipped.MaintainerCanModify, flipped.HeadRepo = true, true, ""
	}

	flipped.SensitiveFiles = ".github/workflows/ci.yml (Workflows)"
	flipped.Labels, flipped.Branch, flipped.Checks, flipped.Review, flipped.DefaultBranch = "", "", "", "", ""

	var out []Data

	for _, base := range []Data{Sample(kind), flipped} {
		out = append(out, base.WithSession(false, false), base.WithSession(true, false))

		if kind == item.KindPR {
			out = append(out, base.WithSession(true, true))
		}
	}

	return out
}

// sampleRepoVariants returns the sample repository in the clone and in its own worktree,
// both as is and with its optional text empty: no default branch known, and no remote, as
// in a preview. A repository's launch has no item, so no item's value is ever set.
func sampleRepoVariants() []Data {
	bare := SampleRepo()
	bare.DefaultBranch, bare.Remote = "", ""

	out := make([]Data, 0, 4)

	for _, base := range []Data{SampleRepo(), bare} {
		out = append(out, base.WithWorktree(""), base.WithWorktree(sampleRepoWorktree))
	}

	return out
}

// utf16Len counts s in UTF-16 code units.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}

	return n
}

// Placement for the walker's diagnostics: the node a problem is about, as a byte range.
type span struct {
	start, length int
}

// nodeSpan returns the byte range of a field or variable node whose text is text. Go
// places a dotted name such as .Title.Foo.Bar at one of its later parts, so the name is
// found in the body at or before that position.
func nodeSpan(body string, n parse.Node, text string) span {
	pos := int(n.Position())

	for start := min(pos, len(body)-len(text)); start >= max(pos-len(text), 0); start-- {
		if body[start:start+len(text)] == text {
			return span{start: start, length: len(text)}
		}
	}

	return span{start: max(pos, 0), length: len(text)}
}

// blockKeywords are the actions {{end}} closes.
func blockKeywords() map[string]bool {
	return map[string]bool{"if": true, "with": true, "range": true, "define": true, "block": true}
}
