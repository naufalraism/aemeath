package aemeath

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// HTTPError is an error that carries an HTTP status code.
type HTTPError struct {
	Code    int          `json:"-"`
	Message string       `json:"error"`
	Errors  []FieldError `json:"errors,omitempty"`
}

// Error implements the built-in error interface.
func (e *HTTPError) Error() string {
	if e == nil {
		return "a nil *HTTPError was returned as an error; return a plain nil when there is none"
	}
	return e.Message
}

// asHTTP finds the *HTTPError in err. A nil one in it is a mistake of the
// handler (var e *HTTPError; return e), and none.
func asHTTP(err error) (*HTTPError, bool) {
	var he *HTTPError
	ok := errors.As(err, &he) && he != nil
	return he, ok
}

// NewError creates an HTTPError with the given status code and message.
func NewError(code int, msg string) *HTTPError { return &HTTPError{Code: code, Message: msg} }

// BadRequest returns an HTTPError with status 400 and msg, which the client sees.
func BadRequest(msg string) *HTTPError { return NewError(http.StatusBadRequest, msg) }

// Unauthorized returns an HTTPError with status 401 and msg, which the client sees.
func Unauthorized(msg string) *HTTPError { return NewError(http.StatusUnauthorized, msg) }

// Forbidden returns an HTTPError with status 403 and msg, which the client sees.
func Forbidden(msg string) *HTTPError { return NewError(http.StatusForbidden, msg) }

// NotFound returns an HTTPError with status 404 and msg, which the client sees.
func NotFound(msg string) *HTTPError { return NewError(http.StatusNotFound, msg) }

// MethodNotAllowed returns an HTTPError with status 405 and msg, which the client sees.
func MethodNotAllowed(msg string) *HTTPError { return NewError(http.StatusMethodNotAllowed, msg) }

// UnprocessableEntity returns an HTTPError with status 422 and msg, which the client sees.
func UnprocessableEntity(msg string) *HTTPError { return NewError(http.StatusUnprocessableEntity, msg) }

// Conflict returns an HTTPError with status 409 and msg, which the client sees.
func Conflict(msg string) *HTTPError { return NewError(http.StatusConflict, msg) }

// PayloadTooLarge returns an HTTPError with status 413 and msg, which the client sees.
func PayloadTooLarge(msg string) *HTTPError { return NewError(http.StatusRequestEntityTooLarge, msg) }

// UnsupportedMediaType returns an HTTPError with status 415 and msg, which the client sees.
func UnsupportedMediaType(msg string) *HTTPError {
	return NewError(http.StatusUnsupportedMediaType, msg)
}

// TooManyRequests returns an HTTPError with status 429 and msg, which the client sees.
func TooManyRequests(msg string) *HTTPError { return NewError(http.StatusTooManyRequests, msg) }

// InternalError returns an HTTPError with status 500 and msg, which the client sees.
func InternalError(msg string) *HTTPError { return NewError(http.StatusInternalServerError, msg) }

// StatusClientClosedRequest (499, from nginx) is the status recorded when a
// handler fails with context.Canceled: the client went away (closed the tab,
// timed out, lost the network) before the response was ready. It is not a
// server error, so it is not logged as one and not counted as a 5xx. The
// response is still written with this status: when the client is gone it is
// simply lost, and when it is not (a handler that cancelled a context of its
// own), it gets 499 rather than an empty 200.
const StatusClientClosedRequest = 499

// toHTTPError converts an arbitrary error into an HTTPError. Unknown errors
// become a generic 500 so internal details are never leaked to clients.
func toHTTPError(err error) *HTTPError {
	if he, ok := asHTTP(err); ok {
		return he
	}
	if errors.Is(err, context.Canceled) {
		return NewError(StatusClientClosedRequest, "client closed request")
	}
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return PayloadTooLarge(fmt.Sprintf("request body exceeds the limit of %d bytes", mbe.Limit))
	}
	return NewError(http.StatusInternalServerError, "internal server error")
}

// unexpected reports whether err becomes a 500 whose cause the client never
// sees (not an *HTTPError, a client that left, or a body over its limit):
// the error responder logs those.
func unexpected(err error) bool {
	_, known := asHTTP(err)
	var mbe *http.MaxBytesError
	return !known && !errors.Is(err, context.Canceled) && !errors.As(err, &mbe)
}

// AsHTTPError converts any error into an *HTTPError: an *HTTPError is returned
// as is, an error wrapping context.Canceled becomes 499 (the client left), an
// *http.MaxBytesError (a body over its limit) becomes 413, anything else
// becomes a generic 500 (never leaked). It logs nothing, so
// middleware may call it freely: the error responder logs the cause of a 500
// once, with the request (see App.SetLogger).
func AsHTTPError(err error) *HTTPError { return toHTTPError(err) }

// statusOf is the status an error will produce, without logging anything.
func statusOf(err error) int {
	he, known := asHTTP(err)
	switch {
	case known:
		return he.Code
	case errors.Is(err, context.Canceled):
		return StatusClientClosedRequest
	case errors.As(err, new(*http.MaxBytesError)):
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusInternalServerError
}
