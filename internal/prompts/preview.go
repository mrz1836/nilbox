package prompts

import (
	"context"
	"errors"
	"slices"
	"unicode/utf8"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/item"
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
		return s.alertPreviewData(ctx, req, kinds)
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
// why an item that was asked for isn't used: no item is a repository.
func repoPreviewData(req CheckRequest) (Data, string) {
	data := SampleRepo().WithWorktree(previewWorktree(req, sampleRepoWorktree))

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
