package main

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"
)

// ErrorClassification is the machine-readable classification of a probe error.
// Detail preserves the original error text; it is not a user-facing diagnosis.
type ErrorClassification struct {
	Type   string
	Code   string
	Detail string
}

// ClassifyErrorDetailed extends the legacy classification with a stable errno
// code and the original diagnostic text. The caller supplies the measurement
// stage because the same error can occur during different protocol stages.
func ClassifyErrorDetailed(err error) ErrorClassification {
	if err == nil {
		return ErrorClassification{}
	}

	errType, _ := ClassifyError(err)
	code := syscallCode(err)
	if code == "" {
		switch {
		case errors.Is(err, context.Canceled):
			code = "CANCELED"
		case errors.Is(err, context.DeadlineExceeded):
			code = "DEADLINE_EXCEEDED"
		default:
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				code = "TIMEOUT"
			} else if strings.HasPrefix(errType, "DNS_") {
				code = errType
			}
		}
	}

	return ErrorClassification{Type: errType, Code: code, Detail: err.Error()}
}

func syscallCode(err error) string {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return ""
	}
	codes := map[syscall.Errno]string{
		syscall.ECONNREFUSED: "ECONNREFUSED",
		syscall.ETIMEDOUT:    "ETIMEDOUT",
		syscall.EHOSTUNREACH: "EHOSTUNREACH",
		syscall.ENETUNREACH: "ENETUNREACH",
		syscall.ECONNRESET:   "ECONNRESET",
		syscall.EPIPE:        "EPIPE",
		syscall.ECONNABORTED: "ECONNABORTED",
		syscall.EACCES:       "EACCES",
		syscall.EPERM:        "EPERM",
		syscall.EMFILE:       "EMFILE",
		syscall.ENFILE:       "ENFILE",
		syscall.ENOBUFS:      "ENOBUFS",
		syscall.ENOMEM:       "ENOMEM",
		syscall.EINVAL:       "EINVAL",
	}
	return codes[errno]
}
