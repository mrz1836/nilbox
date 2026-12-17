package desktop_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/mrz1836/nilbox/internal/desktop"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// errDial is a failure with no message for the user.
var errDial = errors.New(`dial tcp: lookup "api.example.com": no such host`)

// detailed is a failure that carries what the window needs to answer it: detail, or a
// question with a command when detail is nil.
type detailed struct {
	err    error
	detail any
}

func (d detailed) Error() string { return d.err.Error() }

func (d detailed) Unwrap() error { return d.err }

func (d detailed) Detail() any {
	if d.detail != nil {
		return d.detail
	}

	return map[string]string{"command": "magex test"}
}

func TestMarshalErrorSendsWhatTheUserIsTold(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "a worded message",
			err:  fmt.Errorf("refresh the inbox: %w", uierr.New("Could not reach GitHub.", errDial)),
			want: `{"message":"Could not reach GitHub."}`,
		},
		{
			name: "the error's own text, as a sentence",
			err:  fmt.Errorf("refresh the inbox: %w", errDial),
			want: `{"message":"Refresh the inbox: dial tcp: lookup \"api.example.com\": no such host."}`,
		},
		{
			name: "what the window needs to answer it",
			err:  fmt.Errorf("start the run: %w", detailed{err: uierr.New("Confirm it first.", errDial)}),
			want: `{"message":"Confirm it first.","detail":{"command":"magex test"}}`,
		},
		{
			name: "a detail that can't be encoded",
			err:  detailed{err: errDial, detail: func() {}},
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if tt.want == "" {
				assert.Nil(t, desktop.MarshalError(tt.err), "the runtime's own encoding")

				return
			}

			assert.JSONEq(t, tt.want, string(desktop.MarshalError(tt.err)))
		})
	}
}

func TestErrorMarshalerLogsEachErrorAndSendsWhatMarshalErrorDoes(t *testing.T) {
	t.Parallel()

	failed := fmt.Errorf("review acme-org/example-repo#42: %w", errDial)

	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{
			name: "a failure",
			err:  failed,
			want: `level=WARN msg="a call from the window failed" error="review acme-org/example-repo#42: dial tcp: ` +
				`lookup \"api.example.com\": no such host" shown="Review acme-org/example-repo#42: dial tcp: lookup \"api.example.com\": no such host."`,
		},
		{
			name: "worded",
			err:  uierr.New("GitHub couldn't be reached.", failed),
			want: `level=WARN msg="a call from the window failed" error="review acme-org/example-repo#42: dial tcp: ` +
				`lookup \"api.example.com\": no such host" shown="GitHub couldn't be reached."`,
		},
		{name: "a call the window gave up on", err: fmt.Errorf("read: %w", context.Canceled), want: `level=DEBUG`},
		{name: "a question for the window", err: detailed{err: failed}, want: `level=DEBUG`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var logs testutil.Logs

			got := desktop.ErrorMarshaler(logs.Logger())(tc.err)

			assert.Equal(t, desktop.MarshalError(tc.err), got)
			assert.Contains(t, logs.String(), tc.want)
		})
	}

	assert.Equal(t, desktop.MarshalError(failed), desktop.ErrorMarshaler(nil)(failed), "a nil logger logs nowhere")
}
