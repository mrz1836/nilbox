//go:build mage

// Package main holds this repository's custom MAGE-X targets.
//
// MAGE-X (magex) supplies the standard targets (build, test, lint, format,
// deps, release) driven by .mage.yaml, so nothing here re-implements them.
// Targets that MAGE-X does not provide are added to this package, one
// namespace per file:
//
//   - brand: generate the frontend theme tokens and app metadata from
//     internal/brand
//   - frontend: install, build, and gate the desktop frontend
//   - app: generate bindings, lint, run, and bundle the desktop app
//   - db: generate and check the typed queries sqlc builds from the SQL
//   - measure: record startup, refresh, launch, and size numbers, and time the
//     window's inbox and Security tab
//   - inspect: look inside a running build from source, through the inspector it
//     carries (internal/devtools)
//   - autopilot: run the eval suite of the plugin Describe it installs in the user's
//     own Claude Code, by hand
//
// The desktop shell itself builds only with the desktop build tag; these
// targets compile on every OS and guard macOS-only steps at run time.
package main
