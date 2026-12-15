package platform

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// Standard public error codes defined in specs/api-contract.md §11.
const (
	CodeBadRequest            = "BAD_REQUEST"
	CodeUnauthenticated       = "UNAUTHENTICATED"
	CodeInvalidCredentials    = "INVALID_CREDENTIALS"
	CodeTokenReuseDetected    = "TOKEN_REUSE_DETECTED"
	CodeEmailNotVerified      = "EMAIL_NOT_VERIFIED"
	CodeAccountSuspended      = "ACCOUNT_SUSPENDED"
	CodeForbidden             = "FORBIDDEN"
	CodeNotFound              = "NOT_FOUND"
	CodeUsernameTaken         = "USERNAME_TAKEN"
	CodeRegistrationConflict  = "REGISTRATION_CONFLICT"
	CodeEmailExistsUnverified = "EMAIL_EXISTS_UNVERIFIED"
	CodeAIJobInProgress       = "AI_JOB_IN_PROGRESS"
	CodeOnboardingRequired    = "ONBOARDING_REQUIRED"
	CodeValidationError       = "VALIDATION_ERROR"
	CodeRateLimited           = "RATE_LIMITED"
	CodeAIQuotaExceeded       = "AI_QUOTA_EXCEEDED"
	CodeInternalError         = "INTERNAL_ERROR"
	CodeServiceUnavailable    = "SERVICE_UNAVAILABLE"
)

const genericInternalErrorMessage = "An internal server error occurred."

// ErrorDetail represents the inner `error` object in the standard API error envelope.
type ErrorDetail struct {
	Code      string              `json:"code"`
	Message   string              `json:"message"`
	Fields    map[string][]string `json:"fields,omitempty"`
	RequestID string              `json:"requestId"`
}

// ErrorResponse implements huma.StatusError, huma.HeadersError, and
// huma.ContentTypeFilter so every error serializes to `{"error": ...}`.
type ErrorResponse struct {
	status    int
	headers   http.Header
	cause     error
	ErrorBody ErrorDetail `json:"error"`
}

// Error returns the human-readable error message.
func (e *ErrorResponse) Error() string {
	if e.ErrorBody.Message != "" {
		return e.ErrorBody.Message
	}
	if e.cause != nil {
		return e.cause.Error()
	}
	return http.StatusText(e.status)
}

// GetStatus returns the HTTP status code for this error.
func (e *ErrorResponse) GetStatus() int {
	if e.status == 0 {
		return http.StatusInternalServerError
	}
	return e.status
}

// GetHeaders returns optional HTTP headers (such as Retry-After).
func (e *ErrorResponse) GetHeaders() http.Header {
	return e.headers
}

// ContentType ensures error responses use application/json instead of application/problem+json.
func (e *ErrorResponse) ContentType(_ string) string {
	return "application/json"
}

// Unwrap exposes an underlying cause for errors.Is / errors.As without serializing it.
func (e *ErrorResponse) Unwrap() error {
	return e.cause
}

// WithRequestID sets the requestId on the error envelope if non-empty.
func (e *ErrorResponse) WithRequestID(requestID string) *ErrorResponse {
	if requestID != "" {
		e.ErrorBody.RequestID = requestID
	}
	return e
}

// WithHeader adds a response header (such as Set-Cookie) to the error response.
func (e *ErrorResponse) WithHeader(key, value string) *ErrorResponse {
	if e.headers == nil {
		e.headers = make(http.Header)
	}
	e.headers.Add(key, value)
	return e
}

// InitHumaErrors overrides Huma's default RFC 9457 error builders with Qafia's envelope.
func InitHumaErrors() {
	huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
		return buildHumaError("", status, msg, errs...)
	}
	huma.NewErrorWithContext = func(ctx huma.Context, status int, msg string, errs ...error) huma.StatusError {
		var requestID string
		if ctx != nil {
			requestID = RequestIDFromContext(ctx.Context())
			if requestID == "" {
				requestID = ctx.Header(HeaderRequestID)
			}
		}
		return buildHumaError(requestID, status, msg, errs...)
	}
}

func buildHumaError(requestID string, status int, msg string, errs ...error) *ErrorResponse {
	var maxBytesErr *http.MaxBytesError
	for _, err := range errs {
		if errors.As(err, &maxBytesErr) {
			return &ErrorResponse{
				status: http.StatusRequestEntityTooLarge,
				cause:  err,
				ErrorBody: ErrorDetail{
					Code:      CodeBadRequest,
					Message:   "Request body exceeds 1 MB limit.",
					RequestID: requestID,
				},
			}
		}
	}

	fields := make(map[string][]string)
	for _, err := range errs {
		if err == nil {
			continue
		}
		var detail *huma.ErrorDetail
		if errors.As(err, &detail) {
			key := normalizeErrorField(detail.Location)
			fields[key] = append(fields[key], detail.Message)
			continue
		}
		if detailer, ok := err.(huma.ErrorDetailer); ok {
			d := detailer.ErrorDetail()
			if d != nil {
				key := normalizeErrorField(d.Location)
				fields[key] = append(fields[key], d.Message)
			}
		}
	}

	code := statusToErrorCode(status, len(fields) > 0)
	message := msg
	if status >= http.StatusInternalServerError && status != http.StatusServiceUnavailable {
		message = genericInternalErrorMessage
	} else if message == "" {
		message = http.StatusText(status)
	}

	var outFields map[string][]string
	if len(fields) > 0 {
		outFields = fields
	}

	return &ErrorResponse{
		status: status,
		ErrorBody: ErrorDetail{
			Code:      code,
			Message:   message,
			Fields:    outFields,
			RequestID: requestID,
		},
	}
}

func normalizeErrorField(location string) string {
	loc := strings.TrimSpace(location)
	for _, prefix := range []string{"body.", "query.", "path.", "header."} {
		if strings.HasPrefix(loc, prefix) {
			trimmed := strings.TrimPrefix(loc, prefix)
			if trimmed != "" {
				return trimmed
			}
		}
	}
	if loc == "" {
		return "request"
	}
	return loc
}

func statusToErrorCode(status int, hasFields bool) string {
	switch status {
	case http.StatusBadRequest:
		return CodeBadRequest
	case http.StatusUnauthorized:
		return CodeUnauthenticated
	case http.StatusForbidden:
		return CodeForbidden
	case http.StatusNotFound:
		return CodeNotFound
	case http.StatusConflict:
		return "CONFLICT"
	case http.StatusUnprocessableEntity:
		return CodeValidationError
	case http.StatusTooManyRequests:
		return CodeRateLimited
	case http.StatusServiceUnavailable:
		return CodeServiceUnavailable
	default:
		if hasFields {
			return CodeValidationError
		}
		if status >= http.StatusInternalServerError {
			return CodeInternalError
		}
		return CodeBadRequest
	}
}

// NewAppError builds an ErrorResponse with an explicit HTTP status, code, and message.
func NewAppError(status int, code, message string) *ErrorResponse {
	return &ErrorResponse{
		status: status,
		ErrorBody: ErrorDetail{
			Code:    code,
			Message: message,
		},
	}
}

// BadRequest creates a 400 BAD_REQUEST error.
func BadRequest(message string) *ErrorResponse {
	return NewAppError(http.StatusBadRequest, CodeBadRequest, message)
}

// Unauthorized creates a 401 error (defaults to UNAUTHENTICATED).
func Unauthorized(code, message string) *ErrorResponse {
	if code == "" {
		code = CodeUnauthenticated
	}
	return NewAppError(http.StatusUnauthorized, code, message)
}

// Forbidden creates a 403 error (defaults to FORBIDDEN).
func Forbidden(code, message string) *ErrorResponse {
	if code == "" {
		code = CodeForbidden
	}
	return NewAppError(http.StatusForbidden, code, message)
}

// NotFound creates a 404 error (defaults to NOT_FOUND).
func NotFound(code, message string) *ErrorResponse {
	if code == "" {
		code = CodeNotFound
	}
	return NewAppError(http.StatusNotFound, code, message)
}

// Conflict creates a 409 error with the specified domain code.
func Conflict(code, message string) *ErrorResponse {
	return NewAppError(http.StatusConflict, code, message)
}

// ValidationError creates a 422 VALIDATION_ERROR with field messages.
func ValidationError(message string, fields map[string][]string) *ErrorResponse {
	if message == "" {
		message = "One or more fields are invalid."
	}
	return &ErrorResponse{
		status: http.StatusUnprocessableEntity,
		ErrorBody: ErrorDetail{
			Code:    CodeValidationError,
			Message: message,
			Fields:  fields,
		},
	}
}

// OnboardingRequired creates a 422 ONBOARDING_REQUIRED error for first-time OAuth signup.
func OnboardingRequired(message string) *ErrorResponse {
	return NewAppError(http.StatusUnprocessableEntity, CodeOnboardingRequired, message)
}

// RateLimited creates a 429 error with a Retry-After header in seconds.
func RateLimited(code, message string, retryAfterSeconds int) *ErrorResponse {
	if code == "" {
		code = CodeRateLimited
	}
	if retryAfterSeconds < 1 {
		retryAfterSeconds = 1
	}
	headers := make(http.Header)
	headers.Set("Retry-After", strconv.Itoa(retryAfterSeconds))
	return &ErrorResponse{
		status:  http.StatusTooManyRequests,
		headers: headers,
		ErrorBody: ErrorDetail{
			Code:    code,
			Message: message,
		},
	}
}

// AIQuotaExceeded creates a 429 AI_QUOTA_EXCEEDED error with a Retry-After header.
func AIQuotaExceeded(message string, retryAfterSeconds int) *ErrorResponse {
	return RateLimited(CodeAIQuotaExceeded, message, retryAfterSeconds)
}

// Internal wraps an unexpected error as a masked 500 INTERNAL_ERROR response.
func Internal(err error) *ErrorResponse {
	return &ErrorResponse{
		status: http.StatusInternalServerError,
		cause:  err,
		ErrorBody: ErrorDetail{
			Code:    CodeInternalError,
			Message: genericInternalErrorMessage,
		},
	}
}

// ServiceUnavailable creates a 503 SERVICE_UNAVAILABLE error.
func ServiceUnavailable(message string) *ErrorResponse {
	return NewAppError(http.StatusServiceUnavailable, CodeServiceUnavailable, message)
}

// WriteHumaErrorResponse writes a standard ErrorResponse directly from Huma middleware,
// preserving custom error codes, headers (such as Retry-After), and requestId.
func WriteHumaErrorResponse(ctx huma.Context, errResp *ErrorResponse) {
	if ctx == nil || errResp == nil {
		return
	}
	reqID := RequestIDFromContext(ctx.Context())
	if reqID == "" {
		reqID = ctx.Header(HeaderRequestID)
	}
	errResp = errResp.WithRequestID(reqID)
	for k, vals := range errResp.GetHeaders() {
		for _, v := range vals {
			ctx.SetHeader(k, v)
		}
	}
	ctx.SetHeader("Content-Type", "application/json; charset=utf-8")
	ctx.SetStatus(errResp.GetStatus())
	_ = json.NewEncoder(ctx.BodyWriter()).Encode(errResp)
}

// WriteJSONError writes a standard JSON error envelope for non-Huma middleware/handlers.
func WriteJSONError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	reqID := RequestIDFromContext(r.Context())
	if reqID == "" {
		reqID = w.Header().Get(HeaderRequestID)
	}
	resp := ErrorResponse{
		status: status,
		ErrorBody: ErrorDetail{
			Code:      code,
			Message:   message,
			RequestID: reqID,
		},
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}
