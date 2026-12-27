package realtime

import (
	"context"
	"errors"
	"fmt"
	"net"

	"github.com/coder/websocket"
)

// Values of [Error.Kind].
const (
	// KindInvalidSettings means the session was not started because its settings are invalid.
	KindInvalidSettings = "invalid_settings"
	// KindNetwork means the server could not be reached or the connection was lost.
	KindNetwork = "network"
	// KindTimeout means a deadline expired.
	KindTimeout = "timeout"
	// KindCancelled means the caller canceled the session.
	KindCancelled = "cancelled"
	// KindHTTP means the server refused the session. [Error.Status] holds its answer.
	KindHTTP = "http"
	// KindResponse means the server reported an error.
	KindResponse = "response"
	// KindResponseTooLarge means a message or transcript exceeds a client limit.
	KindResponseTooLarge = "response_too_large"
	// KindMalformedResponse means a message could not be decoded.
	KindMalformedResponse = "malformed_response"
	// KindUnexpectedResponse means the server did not accept the session or its settings.
	KindUnexpectedResponse = "unexpected_response"
	// KindIncompleteResponse means the server finished without a complete transcript.
	KindIncompleteResponse = "incomplete_response"
	// KindCredentialReflection means the server repeated the API key and its text was discarded.
	KindCredentialReflection = "credential_reflection"
)

// Error describes a failed session without exposing credentials, transcripts,
// or the server's own text. [Open], [Options.Validate], and [Result.Err] return
// it for every failure except [ErrAudioOverflow]. Use [errors.AsType] with
// *Error to inspect it.
//
// Kind is one of these values:
//   - before connecting: [KindInvalidSettings]
//   - while connecting: [KindHTTP], with Status set, if the server answered
//     but refused the session
//   - at any time: [KindNetwork], [KindTimeout], [KindCancelled]
//   - from the server's messages: [KindResponse], [KindResponseTooLarge],
//     [KindMalformedResponse], [KindUnexpectedResponse],
//     [KindIncompleteResponse], [KindCredentialReflection]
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
	return (target == context.Canceled && e.Kind == KindCancelled) || (target == context.DeadlineExceeded && e.Kind == KindTimeout)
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
		return &Error{Kind: KindTimeout, Message: message}
	case ctx.Err() != nil:
		return &Error{Kind: KindCancelled, Message: message}
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &networkError) && networkError.Timeout():
		return &Error{Kind: KindTimeout, Message: message}
	case errors.Is(err, websocket.ErrMessageTooBig):
		return &Error{Kind: KindResponseTooLarge, Message: "realtime server message exceeded its size limit"}
	}
	return &Error{Kind: KindNetwork, Message: message}
}
