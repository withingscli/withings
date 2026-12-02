package envelope

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

type Kind string

const (
	KindOK        Kind = "ok"
	KindInternal  Kind = "internal"
	KindAuth      Kind = "auth"
	KindUsage     Kind = "usage"
	KindConfig    Kind = "config"
	KindAPI       Kind = "api"
	KindNetwork   Kind = "network"
	KindRateLimit Kind = "ratelimit"
	KindForbidden Kind = "forbidden"
)

const (
	ExitOK        = 0
	ExitInternal  = 1
	ExitAuth      = 2
	ExitUsage     = 3
	ExitConfig    = 4
	ExitAPI       = 5
	ExitNetwork   = 6
	ExitRateLimit = 7
	ExitForbidden = 8
)

var exitCodes = map[Kind]int{
	KindOK:        ExitOK,
	KindInternal:  ExitInternal,
	KindAuth:      ExitAuth,
	KindUsage:     ExitUsage,
	KindConfig:    ExitConfig,
	KindAPI:       ExitAPI,
	KindNetwork:   ExitNetwork,
	KindRateLimit: ExitRateLimit,
	KindForbidden: ExitForbidden,
}

func ExitCode(k Kind) int {
	if c, ok := exitCodes[k]; ok {
		return c
	}
	return ExitInternal
}

type Error struct {
	Kind    Kind   `json:"kind"`
	Code    int    `json:"code"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	Status  int    `json:"status,omitempty"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s/%s: %s", e.Kind, e.Reason, e.Message)
}

func New(kind Kind, reason, message, hint string) *Error {
	return &Error{Kind: kind, Code: ExitCode(kind), Reason: reason, Message: message, Hint: hint}
}

type wire struct {
	Err *Error `json:"error"`
}

func (e *Error) Write(w io.Writer) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(wire{Err: e}); err != nil {
		fmt.Fprintf(w, `{"error":{"kind":"internal","code":1,"reason":"envelope_marshal","message":%q}}`+"\n", err.Error())
		return
	}
	w.Write(buf.Bytes())
}

func From(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return New(KindInternal, "unexpected", err.Error(), "")
}
