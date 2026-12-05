//go:build desktop && !devtools

package main

import (
	"log/slog"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/mrz1836/nilbox/internal/core"
	"github.com/mrz1836/nilbox/internal/event"
)

// devKit is the inspector's place in a build without it: a release, or a rehearsal of
// one, which magex never builds with the devtools tag. Every method leaves the app as it
// is; devtools_desktop.go has the inspector a build from source carries.
type devKit struct{}

// newDevKit returns the inspector that isn't there.
func newDevKit() *devKit {
	return &devKit{}
}

// logger returns logger as it is.
func (*devKit) logger(logger *slog.Logger) *slog.Logger {
	return logger
}

// sink returns next as it is.
func (*devKit) sink(next event.Sink) event.Sink {
	return next
}

// configure leaves the app's options as they are.
func (*devKit) configure(*application.Options) {}

// sampleMode leaves the core's options as they are: a release never runs on sample data.
func (*devKit) sampleMode(launch, *core.Options) {}

// start does nothing: a release has no sample security alerts.
func (*devKit) start(*application.App, launch, *core.Core) {}

// menu adds nothing to the menu bar's menu.
func (*devKit) menu(*application.Menu, func()) {}

// redrawMenu never redraws the menu bar's menu.
func (*devKit) redrawMenu(func()) {}

// stop does nothing.
func (*devKit) stop() {}
