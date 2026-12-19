package sapien

import "github.com/gs-sinha/sapien/internal/errs"

// Error codes, same names as internal/errs.
const (
	WorkspaceNotFound Code = errs.WorkspaceNotFound
	ServiceSource     Code = errs.ServiceSource
	ServiceNotFound   Code = errs.ServiceNotFound
	ContractParse     Code = errs.ContractParse
	OperationNotFound Code = errs.OperationNotFound
	FlowNotFound      Code = errs.FlowNotFound
	FlowInvalid       Code = errs.FlowInvalid
	Expr              Code = errs.Expr
	InputMissing      Code = errs.InputMissing
	EnvNotFound       Code = errs.EnvNotFound
	SecretMissing     Code = errs.SecretMissing
	HTTPTransport     Code = errs.HTTPTransport
	AssertionFailed   Code = errs.AssertionFailed
	UntilTimeout      Code = errs.UntilTimeout
	Cancelled         Code = errs.Cancelled
	PermissionDenied  Code = errs.PermissionDenied
	ProductionBlocked Code = errs.ProductionBlocked
	RunNotFound       Code = errs.RunNotFound
	MemoryNotFound    Code = errs.MemoryNotFound
	ExampleNotFound   Code = errs.ExampleNotFound
	DocNotFound       Code = errs.DocNotFound
	FrictionNotFound  Code = errs.FrictionNotFound
	Conflict          Code = errs.Conflict
	Invalid           Code = errs.Invalid
	NotImplemented    Code = errs.NotImplemented
	DaemonUnavailable Code = errs.DaemonUnavailable
	Internal          Code = errs.Internal
)

// CodeOf returns the code of err, or Internal for errors that are not
// structured Sapien errors.
func CodeOf(err error) Code { return errs.CodeOf(err) }

// NewError creates a structured error with a code and a formatted message,
// for guard implementations that refuse a call (e.g. with PermissionDenied).
func NewError(code Code, format string, args ...any) *Error { return errs.New(code, format, args...) }
