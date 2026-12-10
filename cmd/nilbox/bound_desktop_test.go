//go:build desktop

package main

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/core"
	"github.com/mrz1836/nilbox/internal/desktop"
	"github.com/mrz1836/nilbox/internal/pane"
	"github.com/mrz1836/nilbox/internal/scriptrun"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// errAsks is the refusal the probe service's method fails with.
var errAsks = errors.New("the command needs the user's trust")

// askingError refuses until the window answers its detail, as a repository command's
// trust question does.
type askingError struct{ err error }

func (e askingError) Error() string { return e.err.Error() }
func (e askingError) Unwrap() error { return e.err }
func (askingError) Detail() any     { return map[string]string{"ref": "t3:check"} }

// probe is a bound service whose method fails with a worded refusal and its detail.
type probe struct{}

// Fail refuses, as Run refuses a command the user hasn't confirmed.
func (*probe) Fail() error {
	return askingError{err: uierr.New("Confirm it before it runs.", errAsks)}
}

// TestABoundMethodsErrorReachesTheWindowWorded binds a service as the app binds every
// service and calls its failing method through the desktop runtime's own bindings: the
// cause the window gets holds what the user is told and the detail it answers. The runtime
// encodes a bound method's error with its service's marshaler alone, so this fails if a
// runtime upgrade or a change to bindService drops either.
//
//nolint:paralleltest // application.New sets the runtime's one global application
func TestABoundMethodsErrorReachesTheWindowWorded(t *testing.T) {
	application.New(application.Options{Name: brand.Name, MarshalError: desktop.MarshalError})

	bindings := application.NewBindings(desktop.MarshalError, nil)
	require.NoError(t, bindings.Add(bindService(&probe{})))

	typ := reflect.TypeFor[probe]()
	method := bindings.Get(&application.CallOptions{MethodName: typ.PkgPath() + "." + typ.Name() + ".Fail"})
	require.NotNil(t, method, "the probe's method is bound")

	_, err := method.Call(t.Context(), nil)

	var callErr *application.CallError
	require.ErrorAs(t, err, &callErr)

	cause, err := json.Marshal(callErr.Cause)
	require.NoError(t, err)
	assert.JSONEq(t, `{"message":"Confirm it before it runs.","detail":{"ref":"t3:check"}}`, string(cause))
}

// TestSettingsPaneIsBoundAndItsRefusalReachesTheWindowWorded binds Pane's service as the app
// binds what the core lists (bind, which fails for a type no binder wraps) and turns off
// Pane's analytics through the runtime's own bindings with no Pane installed: the window gets
// the refusal's words, and nothing is run.
//
//nolint:paralleltest // application.New sets the runtime's one global application
func TestSettingsPaneIsBoundAndItsRefusalReachesTheWindowWorded(t *testing.T) {
	application.New(application.Options{Name: brand.Name, MarshalError: desktop.MarshalError})

	nothing := &testutil.Runner{Err: errAsks}
	bound, err := bind(pane.NewService(pane.Launcher{Run: nothing, Home: t.TempDir(), Dirs: []string{t.TempDir()}}))
	require.NoError(t, err, "a binder wraps Pane's service")

	bindings := application.NewBindings(desktop.MarshalError, nil)
	require.NoError(t, bindings.Add(bound))

	typ := reflect.TypeFor[pane.Service]()
	method := bindings.Get(&application.CallOptions{MethodName: typ.PkgPath() + "." + typ.Name() + ".TurnOffAnalytics"})
	require.NotNil(t, method, "Turn off is bound")

	_, err = method.Call(t.Context(), nil)

	var callErr *application.CallError
	require.ErrorAs(t, err, &callErr)

	cause, err := json.Marshal(callErr.Cause)
	require.NoError(t, err)
	assert.JSONEq(t, `{"message":"Pane isn't installed, so it has nothing to turn off."}`, string(cause))
	assert.Empty(t, nothing.Calls())
}

// TestCancelledRunReadsThroughTheBinding exercises the point where Wails turns any
// returned error into a failed call, including an error wrapping context.Canceled.
//
//nolint:paralleltest // application.New sets the runtime's one global application
func TestCancelledRunReadsThroughTheBinding(t *testing.T) {
	application.New(application.Options{Name: brand.Name})
	paths := appdata.NewPaths(t.TempDir())
	testutil.DBFile(t, paths.DB)

	c, err := core.Bootstrap(t.Context(), core.Options{Home: t.TempDir(), Paths: paths, Runner: &testutil.Runner{Err: errAsks}})
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })

	bound, err := bind(c.ScriptRuns)
	require.NoError(t, err)
	bindings := application.NewBindings(desktop.MarshalError, nil)
	require.NoError(t, bindings.Add(bound))

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	deadline, stop := context.WithTimeout(t.Context(), 0)
	defer stop()

	typ := reflect.TypeFor[scriptrun.Service]()
	serviceName := typ.PkgPath() + "." + typ.Name()

	for _, tc := range []struct {
		name string
		args []json.RawMessage
	}{
		{"Run", []json.RawMessage{json.RawMessage("1")}},
		{"Runs", []json.RawMessage{json.RawMessage("{}")}},
		{"Output", []json.RawMessage{json.RawMessage("1"), json.RawMessage("0"), json.RawMessage("0")}},
	} {
		method := bindings.Get(&application.CallOptions{MethodName: serviceName + "." + tc.name})
		require.NotNil(t, method)

		_, err = method.Call(ctx, tc.args)
		require.NoError(t, err, tc.name)

		_, err = method.Call(deadline, tc.args)
		require.ErrorContains(t, err, context.DeadlineExceeded.Error(), tc.name)
	}

	_, err = scriptrun.NewService(c.Runs).Run(ctx, 1)
	require.ErrorIs(t, err, context.Canceled, "Go callers must be able to tell that no run was read")

	require.NoError(t, c.DB.Close())
	_, err = c.ScriptRuns.Run(ctx, 1)
	require.ErrorContains(t, err, "database is closed", "a canceled context must still report an independent read failure")
}
