package inference

import (
	"context"
	"errors"
	"fmt"
	"net"
)

// Error describes an inference failure without exposing request data or peer bodies.
// Use [errors.AsType] with *Error to inspect Kind and Status. Status is zero
// when the error carries no HTTP status code.
type Error struct {
	Kind    string
	Status  int
	Message string
}

// Is lets [errors.Is] match cancelled and timeout errors against
// [context.Canceled] and [context.DeadlineExceeded], respectively.
func (e *Error) Is(target error) bool {
	return (target == context.Canceled && e.Kind == "cancelled") || (target == context.DeadlineExceeded && e.Kind == "timeout")
}

// Error formats the classification, optional HTTP status, and client message.
func (e *Error) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("%s (%d): %s", e.Kind, e.Status, e.Message)
	}
	return e.Kind + ": " + e.Message
}

// DiagnosticKind exposes only the bounded client classification to logs.
func (e *Error) DiagnosticKind() string { return e.Kind }

func requestFailure(err error, ctx context.Context, operation string) *Error {
	if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		return &Error{Kind: "cancelled", Message: operation + " cancelled"}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: "timeout", Message: operation + " timed out"}
	}
	var networkError net.Error
	if errors.As(err, &networkError) && networkError.Timeout() {
		return &Error{Kind: "timeout", Message: operation + " timed out"}
	}
	return &Error{Kind: "network", Message: operation + " failed"}
}

// responseFailure keeps cancellation and deadlines distinguishable from a
// connection that failed while the response body was being read.
func responseFailure(err error, ctx context.Context, operation, message string) *Error {
	if failure := requestFailure(err, ctx, operation); failure.Kind != "network" {
		return failure
	}
	return &Error{Kind: "response", Message: message}
}

// FileStreamUnsupportedError indicates that a profile, server, or response
// format did not support the requested file stream. Reason identifies the
// cause. PartialText may contain private text accepted before an incompatible
// event. Treat it as provisional and keep it out of logs.
type FileStreamUnsupportedError struct {
	Reason      string
	PartialText string
}

// Error describes the failure without including PartialText.
func (e *FileStreamUnsupportedError) Error() string {
	return "stream_unsupported: streamed file transcript unavailable"
}

// DiagnosticKind exposes only the bounded client classification to logs.
func (e *FileStreamUnsupportedError) DiagnosticKind() string { return "stream_unsupported" }
