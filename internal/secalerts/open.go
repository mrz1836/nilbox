package secalerts

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/repo"
)

// OpenAlert is one open alert, by its key, with its card's part of it: what a fix's prompt
// is filled in from, and what the prompt editor previews one with. Found is false, and the
// rest empty, for an alert not open, one of a repository the sweep no longer reads, a
// generic secret while their switch is off, and every alert while the Security tab is off.
// It never holds a secret.
type OpenAlert struct {
	Found bool `json:"found"`

	// Kind is the alert's kind, and Owner and Name its repository.
	Kind  Kind   `json:"kind"`
	Owner string `json:"owner"`
	Name  string `json:"name"`

	// Alert is the alert itself, as its card's row holds it.
	Alert Alert `json:"alert"`

	// Advisory is a Dependabot alert's, Rule a code scanning alert's, and Secret a secret
	// scanning alert's, as its card shows them; nil for the other kinds.
	Advisory *Advisory `json:"advisory"`
	Rule     *Rule     `json:"rule"`
	Secret   *Secret   `json:"secret"`

	// Sample reports one of the sample alerts a source standing in holds (StandIn), whose
	// repository is a sample: no fix is launched for it.
	Sample bool `json:"sample"`

	// NoAlert reports a row the clones alone raised (Blast.Key): GitHub shows no Dependabot
	// alert of the advisory on the repository, so a fix's prompt names the advisory, never
	// an alert to close.
	NoAlert bool `json:"noAlert"`
}

// OpenAlert returns the open alert with key, as the Security tab names it (Alert.Key), with
// what its card says of it; or, for the key of a row the clones alone raise (Blast.Key),
// that advisory on that repository, while the row stands: no alert of it open or closed
// there, and its clone requiring the package at a version it covers, its manifest and the
// version it requires for the alert's, and the advisory's range it is in. It asks GitHub
// nothing, runs nothing, and finds nothing while the switch is off.
func (s *Service) OpenAlert(ctx context.Context, key string) (OpenAlert, error) {
	open, err := OpenAlerts(ctx, s, []string{key})
	if err != nil || len(open) == 0 {
		return OpenAlert{}, err
	}

	return open[0], nil
}

// OpenAlerts returns the open alerts with keys, each as OpenAlert gives it (Found false for
// one not open), in the order of keys, from one read: what a launch of many alerts of one
// repository in one session checks each of. While the switch is off it finds none. It
// asks GitHub nothing.
//
// It is a function, not a bound method, so the window never reaches it: the launcher reads
// the alerts of a batch with it, from Go.
func OpenAlerts(ctx context.Context, s *Service, keys []string) ([]OpenAlert, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	out := make([]OpenAlert, len(keys))

	cfg, err := s.settings.Security(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the Security tab's settings: %w", err)
	}

	if !cfg.Enabled || len(keys) == 0 {
		return out, nil
	}

	alerts, err := s.shownAlerts(ctx, cfg)
	if err != nil {
		return nil, err
	}

	return s.openEach(ctx, alerts, keys)
}

// openEach finds each of keys among alerts, the open alerts, as OpenAlerts gives it, the
// rows the clones alone raise in their blast radius, in the order of keys. The caller holds
// s.swap to read.
func (s *Service) openEach(ctx context.Context, alerts []shownAlert, keys []string) ([]OpenAlert, error) {
	out := make([]OpenAlert, len(keys))

	// The blast radius is worked out only for a row the clones alone raise.
	var (
		radii map[string]cardRadius
		err   error
	)

	if slices.ContainsFunc(keys, isBlastKey) {
		if radii, err = s.radiusOf(ctx, s.keptRadius(), alerts); err != nil {
			return nil, err
		}
	}

	byKey := make(map[string]shownAlert, len(alerts))
	for _, a := range alerts {
		byKey[a.key()] = a
	}

	for i, key := range keys {
		if r, ghsa, ok := parseBlastKey(key); ok {
			out[i] = s.openBlast(radii, r, ghsa)
		} else if a, found := byKey[key]; found {
			out[i] = openAlertOf(a)
			out[i].Sample = s.sample
		}
	}

	return out, nil
}

// isBlastKey reports the key of a row the clones alone raise (Blast.Key).
func isBlastKey(key string) bool {
	_, _, ok := parseBlastKey(key)

	return ok
}

// openBlast is the row of the advisory ghsa's blast radius on r, among radii, the blast
// radius of the open alerts, as OpenAlert gives it: its stand-in alert, keyed by the row's
// own key, with the clone's manifest and requirement, the advisory's page for the alert's,
// and the advisory as the row's range has it; Found false for none, or one behind, which
// no fix launches on.
func (s *Service) openBlast(radii map[string]cardRadius, r repo.Name, ghsa string) OpenAlert {
	c, row, ok := radiusRowOf(radii, ghsa, r)
	if !ok || row.behind {
		return OpenAlert{}
	}

	open := openAlertOf(row.alert(&c))
	open.Alert.Key, open.Sample, open.NoAlert = blastKey(r, ghsa), s.sample, true

	return open
}

// openAlertOf is the shown alert a as OpenAlert gives it: its own part, from its own fields
// (describeAlert), whichever card it is on, so a fix's prompt names the alert's own
// advisory, never another of its package card's.
func openAlertOf(a shownAlert) OpenAlert {
	advisory, rule, secret := describeAlert(a.kind, a.row.group, a.row.fields)

	return OpenAlert{
		Found: true, Kind: a.kind, Owner: a.repo.Owner, Name: a.repo.Repo, Alert: buildAlert(a, placing{}),
		Advisory: advisory, Rule: rule, Secret: secret,
	}
}

// secretProviders are the issuers of the secret types whose names start with their key, as
// GitHub names the types: who a leaked one is revoked with.
func secretProviders() map[string]string {
	return map[string]string{
		"adafruit": "Adafruit", "alibaba": "Alibaba Cloud", "anthropic": "Anthropic", "asana": "Asana",
		"atlassian": "Atlassian", "aws": "Amazon Web Services", "azure": "Microsoft Azure", "cloudflare": "Cloudflare",
		"databricks": "Databricks", "datadog": "Datadog", "digitalocean": "DigitalOcean", "discord": "Discord",
		"docker": "Docker", "doppler": "Doppler", "dropbox": "Dropbox", "figma": "Figma", "github": "GitHub",
		"gitlab": "GitLab", "google": "Google", "hashicorp": "HashiCorp", "heroku": "Heroku",
		"huggingface": "Hugging Face", "linear": "Linear", "mailchimp": "Mailchimp", "mailgun": "Mailgun",
		"new_relic": "New Relic", "notion": "Notion", "npm": "npm", "nuget": "NuGet", "okta": "Okta",
		"openai": "OpenAI", "planetscale": "PlanetScale", "postman": "Postman", "pulumi": "Pulumi", "pypi": "PyPI",
		"rubygems": "RubyGems", "sendgrid": "SendGrid", "sentry": "Sentry", "shopify": "Shopify", "slack": "Slack",
		"square": "Square", "stripe": "Stripe", "supabase": "Supabase", "telegram": "Telegram", "twilio": "Twilio",
		"vercel": "Vercel",
	}
}

// secretProvider is who issued a secret of secretType, as GitHub names the type, such as
// GitHub for github_personal_access_token: the provider whose key starts the type, followed
// by an underscore or ending it; "" for a generic type, which no provider issues, and for a
// type this build doesn't know.
func secretProvider(secretType string) string {
	if isGeneric(secretType) {
		return ""
	}

	best, provider := 0, ""

	for prefix, name := range secretProviders() {
		matches := secretType == prefix || strings.HasPrefix(secretType, prefix+"_")
		if matches && len(prefix) > best {
			best, provider = len(prefix), name
		}
	}

	return provider
}
