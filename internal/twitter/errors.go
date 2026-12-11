package twitter

import (
	"fmt"

	"github.com/tidwall/gjson"
)

const (
	ErrDependency       = 0
	ErrTimeout          = 29
	ErrInvalidAuth      = 32
	ErrAccountSuspended = 64
	ErrExceedPostLimit  = 88
	ErrInvalidToken     = 89
	ErrOverCapacity     = 130
	ErrBadAuthData      = 215
	ErrAccountLocked    = 326
	ErrCSRFMismatch     = 353
)

// IsFatalAccountError reports whether a Twitter API error code indicates that
// the account/cookie itself cannot be used (suspended, locked, expired, or
// invalid auth/CSRF) and should be immediately marked unavailable instead of retried.
func IsFatalAccountError(code int) bool {
	switch code {
	case ErrInvalidAuth, ErrAccountSuspended, ErrInvalidToken, ErrBadAuthData, ErrAccountLocked, ErrCSRFMismatch:
		return true
	default:
		return false
	}
}

func extractErrorCode(entry gjson.Result) int {
	if codej := entry.Get("extensions.code"); codej.Type == gjson.Number {
		return int(codej.Int())
	}
	if codej := entry.Get("code"); codej.Type == gjson.Number {
		return int(codej.Int())
	}
	return -1
}

func CheckApiResp(body []byte) error {
	errs := gjson.GetBytes(body, "errors")
	if !errs.Exists() || !errs.IsArray() {
		return nil
	}
	entries := errs.Array()
	if len(entries) == 0 {
		return nil
	}

	// Prioritize any fatal account error regardless of its index in the array.
	for _, entry := range entries {
		if c := extractErrorCode(entry); IsFatalAccountError(c) {
			return NewTwitterApiError(c, string(body))
		}
	}

	code := extractErrorCode(entries[0])

	data := gjson.GetBytes(body, "data")
	hasData := data.Exists() && data.Type != gjson.Null && (!data.IsObject() || len(data.Map()) > 0)
	if hasData && code == 214 {
		return nil
	}

	return NewTwitterApiError(code, string(body))
}

type TwitterApiError struct {
	Code int
	raw  string
}

func (err *TwitterApiError) Error() string {
	return fmt.Sprintf("Twitter API error (code %d): %s", err.Code, err.getMessage())
}

func (err *TwitterApiError) getMessage() string {
	errors := gjson.Get(err.raw, "errors")
	if errors.Exists() && errors.IsArray() {
		entries := errors.Array()
		for _, entry := range entries {
			if extractErrorCode(entry) == err.Code {
				if msg := entry.Get("message").String(); msg != "" {
					return msg
				}
			}
		}
		if len(entries) > 0 {
			if msg := entries[0].Get("message").String(); msg != "" {
				return msg
			}
		}
	}
	return "unknown error"
}

func NewTwitterApiError(code int, raw string) *TwitterApiError {
	return &TwitterApiError{Code: code, raw: raw}
}
