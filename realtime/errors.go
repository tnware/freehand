package realtime

import (
	"context"
	"errors"
	"fmt"
	"net"
)

// Error describes a failed session without exposing credentials, transcripts,
// or the server's own text. [Open], [Options.Validate], and [Result.Err] return
// it for every failure except [ErrAudioOverflow]. Use [errors.AsType] with
// *Error to inspect it.
//
// Kind is one of these values:
//   - before connecting: "invalid_settings"
//   - while connecting: "http", with Status set, if the server answered but
//     refused the session
//   - at any time: "network", "timeout", "cancelled"
//   - from the server's messages: "response", "response_too_large",
//     "malformed_response", "unexpected_response", "incomplete_response",
//     "credential_reflection"
type Error struct {
	// Kind classifies the failure using one of the values above.
	Kind string
	// Status is the HTTP status code of a refused connection, or zero.
	Status int
	// Message describes the failure in the client's own words.
	Message string
}

// Error returns the client message and any HTTP status.
func (e *Error) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("%s (HTTP %d)", e.Message, e.Status)
	}
	return e.Message
}

// Is lets [errors.Is] match cancelled and timeout errors against
// [context.Canceled] and [context.DeadlineExceeded], respectively.
func (e *Error) Is(target error) bool {
	return (target == context.Canceled && e.Kind == "cancelled") || (target == context.DeadlineExceeded && e.Kind == "timeout")
}

// DiagnosticKind exposes only the bounded client classification to logs.
func (e *Error) DiagnosticKind() string { return e.Kind }

// connectionFailure separates a caller's cancellation and expired deadlines
// from a lost connection. The session cancels its own context with
// [context.DeadlineExceeded] as the cause when a server never finishes.
func connectionFailure(ctx context.Context, err error, message string) *Error {
	var networkError net.Error
	switch {
	case errors.Is(context.Cause(ctx), context.DeadlineExceeded), errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &Error{Kind: "timeout", Message: message}
	case ctx.Err() != nil:
		return &Error{Kind: "cancelled", Message: message}
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &networkError) && networkError.Timeout():
		return &Error{Kind: "timeout", Message: message}
	}
	return &Error{Kind: "network", Message: message}
}
