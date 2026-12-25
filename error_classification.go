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
// code and the original diagnostic text. The measurement caller attaches the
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
			if strings.HasPrefix(errType, "DNS_") {
				code = errType
			} else {
				var netErr net.Error
				if errors.As(err, &netErr) && netErr.Timeout() {
					code = "TIMEOUT"
				}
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
	switch errno {
	case syscall.ECONNREFUSED:
		return "ECONNREFUSED"
	case syscall.ETIMEDOUT:
		return "ETIMEDOUT"
	case syscall.EHOSTUNREACH:
		return "EHOSTUNREACH"
	case syscall.ENETUNREACH:
		return "ENETUNREACH"
	case syscall.ECONNRESET:
		return "ECONNRESET"
	case syscall.EPIPE:
		return "EPIPE"
	case syscall.ECONNABORTED:
		return "ECONNABORTED"
	case syscall.EACCES:
		return "EACCES"
	case syscall.EPERM:
		return "EPERM"
	case syscall.EMFILE:
		return "EMFILE"
	case syscall.ENFILE:
		return "ENFILE"
	case syscall.ENOBUFS:
		return "ENOBUFS"
	case syscall.ENOMEM:
		return "ENOMEM"
	case syscall.EINVAL:
		return "EINVAL"
	default:
		return ""
	}
}
