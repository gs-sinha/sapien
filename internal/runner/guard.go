package runner

import (
	"context"
	"time"

	"github.com/gs-sinha/sapien/internal/errs"
)

// Call describes one outbound HTTP request a run is about to send.
type Call struct {
	RunID, FlowID, StepID, Trigger string
	Operation                      string // canonical operation ID
	Service                        string // service ID that owns the operation
	Env                            string // environment name
	Production                     bool   // environment is marked production
	Method, URL                    string
	Headers                        map[string]string // final headers, auth included; Before may set or delete entries and the edited map is what gets sent
	Body                           any
}

// CallResult is what came back (or the transport error).
type CallResult struct {
	Status   int
	Headers  map[string]string
	Body     []byte
	Duration time.Duration
	Err      error
}

// CallGuard lets an embedder check and amend every outbound call.
type CallGuard interface {
	// Before runs once per HTTP step, after the request is fully built and
	// before the first send attempt (poll/until retries do not call it
	// again). A non-nil error stops the step: it fails as errored with an
	// errs.PermissionDenied error (any error that is not already
	// PermissionDenied is wrapped), and nothing is sent.
	Before(ctx context.Context, c *Call) error
	// After runs once per HTTP step after the final attempt, with the last
	// response or transport error. It is not called when Before refused.
	After(ctx context.Context, c *Call, r *CallResult)
}

// guardDenied makes err an errs.PermissionDenied error.
func guardDenied(err error) error {
	if errs.CodeOf(err) == errs.PermissionDenied {
		return err
	}
	return errs.Wrap(errs.PermissionDenied, err, "call refused by guard")
}
