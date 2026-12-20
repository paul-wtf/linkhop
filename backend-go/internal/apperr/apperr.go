package apperr

import (
	"errors"
	"fmt"

	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/urlparser"
)

type Error struct {
	Code    string
	Status  int
	Message string
	Headers map[string]string
}

func (e *Error) Error() string {
	return e.Message
}

func New(code string, status int, message string) *Error {
	return &Error{Code: code, Status: status, Message: message}
}

type NotFoundError struct {
	Message string
}

func (e *NotFoundError) Error() string {
	return e.Message
}

func SourceNotFound(format string, args ...any) error {
	return &NotFoundError{Message: fmt.Sprintf(format, args...)}
}

func Classify(err error) (int, models.ErrorBody, map[string]string) {
	if ae, ok := errors.AsType[*Error](err); ok {
		return ae.Status, models.ErrorBody{Code: ae.Code, Message: ae.Message}, ae.Headers
	}
	if ue, ok := errors.AsType[*urlparser.UnsupportedError](err); ok {
		return 400, models.ErrorBody{Code: "unsupported_service", Message: ue.Msg}, nil
	}
	if errors.Is(err, urlparser.ErrUnsupportedURL) {
		return 400, models.ErrorBody{Code: "unsupported_service", Message: err.Error()}, nil
	}
	if _, ok := errors.AsType[*NotFoundError](err); ok {
		return 404, models.ErrorBody{Code: "source_unavailable", Message: err.Error()}, nil
	}
	return 500, models.ErrorBody{Code: "server_error", Message: err.Error()}, nil
}
