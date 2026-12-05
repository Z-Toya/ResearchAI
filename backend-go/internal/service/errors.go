package service

import (
	"errors"
	"time"
)

func displayNow() string {
	return time.Now().Format("2006-01-02 15:04")
}

// AppError 表示领域服务抛出的结构化业务错误，由 Handler 层统一映射为 HTTP 状态码与业务码。
type AppError struct {
	Status  int
	Code    int
	Message string
}

func (e *AppError) Error() string {
	return e.Message
}

func BadRequest(msg string) error {
	return &AppError{Status: 400, Code: 40001, Message: msg}
}

func ForbiddenScope(msg string) error {
	return &AppError{Status: 403, Code: 40301, Message: msg}
}

func ForbiddenPrivate(msg string) error {
	return &AppError{Status: 403, Code: 40302, Message: msg}
}

func NotFound(msg string) error {
	return &AppError{Status: 404, Code: 40401, Message: msg}
}

func Conflict(msg string) error {
	return &AppError{Status: 409, Code: 40901, Message: msg}
}

func UpstreamUnavailable(msg string) error {
	return &AppError{Status: 503, Code: 50301, Message: msg}
}

func AsAppError(err error) (*AppError, bool) {
	var target *AppError
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}
