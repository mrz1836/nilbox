package prompts

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// CheckRequest asks to check a prompt being edited and to fill it in for a preview.
type CheckRequest struct {
	// ID is the prompt being edited, or 0 for a new one. It lets the nickname keep its
	// own name and the kind stay covered where the prompt is a default.
	ID int64 `json:"id"`

	// Input is the prompt as it stands in the editor.
	Input Input `json:"input"`

	// ItemID is the inbox item to preview with, or 0 for a sample item. A prompt for
	// repositories previews with a sample repository either way, and one for security
	// alerts with AlertKey's alert or a sample one.
	ItemID int64 `json:"itemId"`

	// AlertKey is the key of the open security alert a prompt for alerts previews with, as
	// the Security tab names it, or "" for a sample alert of the first kind it covers.
	AlertKey string `json:"alertKey"`

	// InWorktree and AtPRHead set the preview session: whether it starts in a worktree
	// and, for a pull request, whether that worktree starts at its head.
	InWorktree bool `json:"inWorktree"`
	AtPRHead   bool `json:"atPrHead"`
}

// CheckResult is what the editor shows for a prompt being edited.
type CheckResult struct {
	// Fields lists problems with the title, nickname, kind, model, effort, and flags.
	Fields []agent.FieldError `json:"fields"`

	// Diagnostics lists problems in the text, placed for the editor.
	Diagnostics []Diagnostic `json:"diagnostics"`

	// Preview is the prompt filled in for the preview item, or "" while the text has
	// errors.
	Preview string `json:"preview"`

	// Notice is the line added after the prompt for an outside contributor's item, or "";
	// always "" for a reply, which goes to GitHub, not to an agent.
	Notice string `json:"notice"`

	// PreviewError says why the preview could not be filled in, or "".
	PreviewError string `json:"previewError"`

	// PreviewNote explains a preview that uses a sample item instead of the one asked
	// for, or "".
	PreviewNote string `json:"previewNote"`

	// Sample reports whether the preview used sample data.
	Sample bool `json:"sample"`

	// Values holds each variable's value for the preview item, as {{.Name}} prints it.
	Values map[string]string `json:"values"`

	// Characters counts the filled-in prompt, notice included.
	Characters int `json:"characters"`
}

// Check checks a prompt being edited, as Create and Update would, and fills it in for a
// preview item: an inbox item when one is named and the prompt applies to it, else
// sample data. Problems are reported in the result; an error means the check itself
// could not run.
func (s *Service) Check(ctx context.Context, req CheckRequest) (CheckResult, error) {
	in := req.Input.normalized()

	var usage Usage

	if req.ID != 0 {
		u, err := s.usageOf(ctx, req.ID)
		if err != nil {
			return CheckResult{}, err
		}

		usage = u
	}

	appliesTo := appliesToOrAny(in.Purpose, in.AppliesTo)

	_, fields := validateFields(ctx, s.store, req.ID, in, usage)
	tmpl, diags := parseFor(in.Purpose, in.Body, appliesTo, in.AlertKinds)

	data, note, sample := s.previewData(ctx, req, appliesTo, in.AlertKinds)
	result := CheckResult{
		Fields: textutil.NonNil(fields), Diagnostics: textutil.NonNil(diags), Values: data.Values(),
		PreviewNote: note, Sample: sample,
	}

	if tmpl == nil {
		return result, nil
	}

	out, err := tmpl.Execute(data)
	if err != nil {
		result.PreviewError = previewMessage(err)

		return result, nil
	}

	result.Preview = out
	result.Characters = utf8.RuneCountInString(out)

	if in.Purpose != PurposeReply {
		result.Notice = Notice(data)
	}

	if result.Notice != "" {
		result.Characters += utf8.RuneCountInString(result.Notice) + 2
	}

	return result, nil
}

// previewData returns the data to preview with, why it had to fall back to sample data for
// an item or an alert that was asked for, or "", and whether the data is a sample. A prompt
// for repositories previews with the sample repository, and one for security alerts, which
// covers the kinds of alert kinds names, with the alert asked for or a sample.
func (s *Service) previewData(ctx context.Context, req CheckRequest, appliesTo AppliesTo, kinds []AlertKind,
) (Data, string, bool) {
	if appliesTo == AppliesToRepo {
		data, note := repoPreviewData(req)

		return data, note, true
	}

	if appliesTo == AppliesToAlert {
		data, note, sample := s.alertPreviewData(ctx, req, kinds)
		if UsesFixUnits(req.Input.Body) {
			data = batchPreview(req, data)
		}

		return data, note, sample
	}

	sample := Sample(item.KindPR)
	if appliesTo == AppliesToIssue {
		sample = Sample(item.KindIssue)
	}

	sample = sample.WithSession(req.InWorktree, req.AtPRHead)

	if req.ItemID == 0 || s.source == nil {
		return sample, "", true
	}

	data, err := s.source.PreviewData(ctx, req.ItemID)
	if err != nil {
		return sample, "That item is no longer in the inbox, so the preview uses a sample.", true
	}

	if kind := data.kind(); !appliesTo.Covers(kind) {
		return sample, "This prompt isn't for " + kind.Plural() + ", so the preview uses a sample.", true
	}

	return data.WithSession(req.InWorktree, req.AtPRHead), "", false
}

// repoPreviewData returns the sample repository a prompt for repositories previews with,
// in the worktree a repository's launch names when the preview session starts in one, and
// why an item that was asked for isn't used: no item is a repository. One that uses a failed
// run's variables previews with the sample run.
func repoPreviewData(req CheckRequest) (Data, string) {
	data := SampleRepo().WithWorktree(previewWorktree(req, sampleRepoWorktree))
	if UsesRun(req.Input.Body) {
		data = SampleRun().WithWorktree(previewWorktree(req, sampleRunWorktree()))
	}

	if req.ItemID != 0 {
		return data, "This prompt is for repositories, so the preview uses a sample."
	}

	return data, ""
}

// alertPreviewData returns the open alert req names, as a fix of it would fill a prompt
// for security alerts that covers kinds in, in the worktree a fix names when the preview
// session starts in one; or, with no alert named, a sample alert of the first kind it
// covers; or that sample, saying why, for an alert no longer open or of a kind the prompt
// doesn't cover, and for an item asked for, which no alert is. It reports whether the data
// is a sample.
func (s *Service) alertPreviewData(ctx context.Context, req CheckRequest, kinds []AlertKind) (Data, string, bool) {
	covered := cleanAlertKinds(kinds)
	if len(covered) == 0 {
		covered = AlertKinds()
	}

	sample := SampleAlert(covered[0]).WithWorktree(previewWorktree(req, sampleAlertWorktree(covered[0])))

	switch {
	case req.AlertKey == "" && req.ItemID != 0:
		return sample, "This prompt is for security alerts, so the preview uses a sample.", true
	case req.AlertKey == "" || s.alerts == nil:
		return sample, "", true
	}

	data, kind, err := s.alerts.AlertPreviewData(ctx, req.AlertKey)
	if err != nil {
		return sample, "That alert is no longer open, so the preview uses a sample.", true
	}

	if !slices.Contains(covered, kind) {
		return sample, "This prompt isn't for " + kind.Plural() + ", so the preview uses a sample.", true
	}

	return data.WithWorktree(previewWorktree(req, alertWorktree(kind, data))), "", false
}

// batchPreview is d, the data a prompt for alerts previews with, as a batch fills a batch
// prompt in: its checklist (alertUnits) and no one alert's values, in the worktree a batch
// on its repository names when the preview session starts in one.
func batchPreview(req CheckRequest, d Data) Data {
	units := alertUnits(d)
	d = d.WithAlert(Alert{}).WithFixUnits(units)

	return d.WithWorktree(previewWorktree(req, BatchTask(repo.Name{Owner: d.Owner, Repo: d.RepoName}, sampleTaskDay)))
}

// alertUnits is the checklist a batch prompt previews with for one open alert, d its fix's
// data: the alert's own fix unit, a Dependabot alert's bump or a code scanning alert's rule
// at its place, the one alert it clears (a row the clones alone raise counted as theirs);
// none for a leaked secret, which no batch takes, or with the batch's units already set.
func alertUnits(d Data) FixUnits {
	switch {
	case len(d.FixUnits) > 0:
		return d.FixUnits
	case d.Package != "":
		u := FixUnit{
			Kind: AlertDependabot, Severity: d.Severity, Alerts: 1, Package: d.Package, Ecosystem: d.Ecosystem,
			Manifest: d.ManifestPath, To: d.PatchedVersion,
		}
		if d.NoAlert {
			u.Alerts, u.Clones = 0, 1
		}

		return FixUnits{u}
	case d.Rule != "":
		u := FixUnit{Kind: AlertCodeScanning, Severity: d.Severity, Alerts: 1, Rule: d.Rule, Tool: d.Tool}
		if path, _, _ := strings.Cut(d.Location, ":"); path != "" {
			u.Places, u.Files = 1, []string{path}
		}

		return FixUnits{u}
	default:
		return nil
	}
}

// previewWorktree is the worktree a preview of a repository's launch starts in: named when
// the preview session starts in one, else none.
func previewWorktree(req CheckRequest, named string) string {
	if req.InWorktree {
		return named
	}

	return ""
}

// previewMessage explains why a prompt could not be filled in for the preview.
func previewMessage(err error) string {
	switch {
	case errors.Is(err, ErrLeadingDash):
		return `For this item the prompt starts with "-", so a launch would be refused. Start it with a word.`
	case errors.Is(err, ErrEmptyPrompt):
		return "For this item the prompt is empty."
	default:
		return uierr.Message(err)
	}
}
