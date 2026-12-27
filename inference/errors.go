package inference

import (
	"context"
	"errors"
	"fmt"
	"net"
)

// Failure kinds. [Error.Kind], [MetadataResult.ErrorKind], and
// [VoicesResult.ErrorKind] use these values, and each documents its own set.
const (
	// KindInvalidSettings means the request was not sent because its settings are invalid.
	KindInvalidSettings = "invalid_settings"
	// KindInvalidFile means the audio is empty, unreadable, or not its stated size.
	KindInvalidFile = "invalid_file"
	// KindRequestTooLarge means the request was not sent because it exceeds a client limit.
	KindRequestTooLarge = "request_too_large"
	// KindRequest means the upload could not be completed.
	KindRequest = "request"
	// KindInvalidURL means a metadata check could not build its address.
	KindInvalidURL = "invalid_url"
	// KindUnsupported means the selected server cannot list voices.
	KindUnsupported = "unsupported"
	// KindNetwork means the server could not be reached or the connection was lost.
	KindNetwork = "network"
	// KindDNS means a metadata check could not find the host name.
	KindDNS = "dns"
	// KindTLS means a metadata check could not verify a secure connection.
	KindTLS = "tls"
	// KindTimeout means a deadline expired.
	KindTimeout = "timeout"
	// KindCancelled means the caller canceled the request.
	KindCancelled = "cancelled"
	// KindHTTP means the server answered with an error status.
	KindHTTP = "http"
	// KindResponse means the response failed or could not be read.
	KindResponse = "response"
	// KindResponseTooLarge means the response exceeds a client limit.
	KindResponseTooLarge = "response_too_large"
	// KindMalformedResponse means the response could not be decoded.
	KindMalformedResponse = "malformed_response"
	// KindUnexpectedResponse means the response has the wrong type or content.
	KindUnexpectedResponse = "unexpected_response"
	// KindEmptyResponse means the server returned no audio.
	KindEmptyResponse = "empty_response"
	// KindIncompleteResponse means the server stopped before the result was complete.
	KindIncompleteResponse = "incomplete_response"
	// KindModelNotListed means the server does not list the model.
	KindModelNotListed = "model_not_listed"
	// KindCredentialReflection means the response repeated the API key and was discarded.
	KindCredentialReflection = "credential_reflection"
)

// Values of [FileStreamUnsupportedError.Reason].
const (
	// StreamReasonProfile means the selected profiles rule out streaming, so
	// nothing was sent.
	StreamReasonProfile = "profile_streaming_unavailable"
	// StreamReasonRejected means the server refused the stream parameter.
	StreamReasonRejected = "stream_parameter_rejected"
	// StreamReasonInvalidEvent means the stream contained an invalid event.
	StreamReasonInvalidEvent = "invalid_sse_event"
	// StreamReasonIncompatible means no event matched the selected profile.
	StreamReasonIncompatible = "incompatible_sse_contract"
)

// Error describes an inference failure without exposing request data or peer bodies.
// Use [errors.AsType] with *Error to inspect Kind and Status. Status is zero
// when the error carries no HTTP status code.
//
// Kind is one of these values:
//   - before sending: [KindInvalidSettings], [KindInvalidFile],
//     [KindRequestTooLarge]
//   - while sending: [KindInvalidFile], [KindRequest], [KindNetwork],
//     [KindTimeout], [KindCancelled]
//   - from the server: [KindHTTP], with Status set
//   - while reading the response: [KindResponse], [KindResponseTooLarge],
//     [KindMalformedResponse], [KindUnexpectedResponse], [KindEmptyResponse],
//     [KindIncompleteResponse], [KindCredentialReflection], [KindTimeout],
//     [KindCancelled]
type Error struct {
	// Kind classifies the failure using one of the values above.
	Kind string
	// Status is the HTTP status code, or zero.
	Status int
	// Message describes the failure in the client's own words.
	Message string
}

// Is lets [errors.Is] match cancelled and timeout errors against
// [context.Canceled] and [context.DeadlineExceeded], respectively.
func (e *Error) Is(target error) bool {
	return (target == context.Canceled && e.Kind == KindCancelled) || (target == context.DeadlineExceeded && e.Kind == KindTimeout)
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
		return &Error{Kind: KindCancelled, Message: operation + " cancelled"}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: KindTimeout, Message: operation + " timed out"}
	}
	var networkError net.Error
	if errors.As(err, &networkError) && networkError.Timeout() {
		return &Error{Kind: KindTimeout, Message: operation + " timed out"}
	}
	return &Error{Kind: KindNetwork, Message: operation + " failed"}
}

// responseFailure keeps cancellation and deadlines distinguishable from a
// connection that failed while the response body was being read.
func responseFailure(err error, ctx context.Context, operation, message string) *Error {
	if failure := requestFailure(err, ctx, operation); failure.Kind != KindNetwork {
		return failure
	}
	return &Error{Kind: KindResponse, Message: message}
}

// FileStreamUnsupportedError indicates that a profile, server, or response
// format did not support the requested file stream. PartialText may contain
// private text accepted before an incompatible event. Treat it as provisional
// and keep it out of logs.
type FileStreamUnsupportedError struct {
	// Reason is one of the StreamReason constants.
	Reason string
	// PartialText is the text accepted before the failure.
	PartialText string
}

// Error describes the failure without including PartialText.
func (e *FileStreamUnsupportedError) Error() string {
	return "stream_unsupported: streamed file transcript unavailable"
}

// DiagnosticKind exposes only the bounded client classification to logs.
func (e *FileStreamUnsupportedError) DiagnosticKind() string { return "stream_unsupported" }
