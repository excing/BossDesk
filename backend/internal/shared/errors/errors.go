package errors

import (
	"errors"
	"net/http"
)

// Code is a canonical machine-readable domain error code.
type Code string

const (
	CodeInvalidInput       Code = "INVALID_INPUT"
	CodeUnauthorized       Code = "UNAUTHORIZED"
	CodeForbidden          Code = "FORBIDDEN"
	CodeNotFound           Code = "NOT_FOUND"
	CodeConflict           Code = "CONFLICT"
	CodeGone               Code = "GONE"
	CodeDependencyCycle    Code = "DEPENDENCY_CYCLE"
	CodeSubtasksUnfinished Code = "SUBTASKS_UNFINISHED"
	CodeInvalidState       Code = "INVALID_STATE"
	CodePayloadTooLarge    Code = "PAYLOAD_TOO_LARGE"
	CodeInternal           Code = "INTERNAL_ERROR"
)

// AppError represents a domain/application error with an optional human/AI message and metadata.
type AppError struct {
	Code       Code
	HTTPStatus int
	Message    string // Default English message (used for AI-facing or fallback)
	Cause      error
	Details    any
}

func (e *AppError) Error() string {
	if e.Cause != nil {
		return e.Message + ": " + e.Cause.Error()
	}
	return e.Message
}

func (e *AppError) Unwrap() error {
	return e.Cause
}

func New(code Code, status int, msg string) *AppError {
	return &AppError{Code: code, HTTPStatus: status, Message: msg}
}

func WithDetails(err *AppError, details any) *AppError {
	cp := *err
	cp.Details = details
	return &cp
}

func Wrap(code Code, status int, msg string, cause error) *AppError {
	return &AppError{Code: code, HTTPStatus: status, Message: msg, Cause: cause}
}

func InvalidInput(msg string) *AppError {
	return New(CodeInvalidInput, http.StatusBadRequest, msg)
}

func Unauthorized(msg string) *AppError {
	return New(CodeUnauthorized, http.StatusUnauthorized, msg)
}

func Forbidden(msg string) *AppError {
	return New(CodeForbidden, http.StatusForbidden, msg)
}

func NotFound(msg string) *AppError {
	return New(CodeNotFound, http.StatusNotFound, msg)
}

func Conflict(msg string) *AppError {
	return New(CodeConflict, http.StatusConflict, msg)
}

func Gone(msg string) *AppError {
	return New(CodeGone, http.StatusGone, msg)
}

func InvalidState(msg string) *AppError {
	return New(CodeInvalidState, http.StatusUnprocessableEntity, msg)
}

func Internal(msg string, cause error) *AppError {
	return Wrap(CodeInternal, http.StatusInternalServerError, msg, cause)
}

// AsAppError extracts an *AppError from err or wraps unknown errors as Internal.
func AsAppError(err error) *AppError {
	if err == nil {
		return nil
	}
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return Internal("internal server error", err)
}
