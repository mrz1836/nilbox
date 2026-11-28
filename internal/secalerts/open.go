package secalerts

import (
	"context"
	"fmt"
	"strings"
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
}

// OpenAlert returns the open alert with key, as the Security tab names it (Alert.Key), with
// what its card says of it. It asks GitHub nothing, and finds nothing while the switch is
// off.
func (s *Service) OpenAlert(ctx context.Context, key string) (OpenAlert, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	cfg, err := s.settings.Security(ctx)
	if err != nil {
		return OpenAlert{}, fmt.Errorf("read the Security tab's settings: %w", err)
	}

	if !cfg.Enabled {
		return OpenAlert{}, nil
	}

	alerts, err := s.shownAlerts(ctx, cfg)
	if err != nil {
		return OpenAlert{}, err
	}

	for _, a := range alerts {
		if a.key() == key {
			open := openAlertOf(a)
			open.Sample = s.sample

			return open, nil
		}
	}

	return OpenAlert{}, nil
}

// openAlertOf is the shown alert a as OpenAlert gives it: its card's part from its own
// fields, as its card describes its newest alert.
func openAlertOf(a shownAlert) OpenAlert {
	card := Card{Kind: a.kind, Group: a.row.group}
	describeCard(&card, a.row.fields)

	return OpenAlert{
		Found: true, Kind: a.kind, Owner: a.repo.Owner, Name: a.repo.Repo, Alert: buildAlert(a, placing{}),
		Advisory: card.Advisory, Rule: card.Rule, Secret: card.Secret,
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
