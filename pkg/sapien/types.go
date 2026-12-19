package sapien

import (
	"github.com/gs-sinha/sapien/internal/domain"
	"github.com/gs-sinha/sapien/internal/engine"
	"github.com/gs-sinha/sapien/internal/env"
	"github.com/gs-sinha/sapien/internal/errs"
	"github.com/gs-sinha/sapien/internal/runner"
)

// Engine facade and its API interfaces and option/result types
// (internal/engine).
type (
	AddFromCheckoutOptions = engine.AddFromCheckoutOptions
	BindOptions            = engine.BindOptions
	BindingInfo            = engine.BindingInfo
	BranchList             = engine.BranchList
	CallRequest            = engine.CallRequest
	CatalogAPI             = engine.CatalogAPI
	ContextAPI             = engine.ContextAPI
	CreateFlowOptions      = engine.CreateFlowOptions
	DirEntry               = engine.DirEntry
	DirListing             = engine.DirListing
	Engine                 = engine.Engine
	EnvAPI                 = engine.EnvAPI
	EventAPI               = engine.EventAPI
	ExampleAPI             = engine.ExampleAPI
	ExampleFromRun         = engine.ExampleFromRun
	FlowAPI                = engine.FlowAPI
	MemoryAPI              = engine.MemoryAPI
	PromotionTarget        = engine.PromotionTarget
	RepoAPI                = engine.RepoAPI
	RescopeOptions         = engine.RescopeOptions
	RunAPI                 = engine.RunAPI
	RunOptions             = engine.RunOptions
	RunnerAPI              = engine.RunnerAPI
	SearchAPI              = engine.SearchAPI
	SemanticPutRequest     = engine.SemanticPutRequest
	ServiceAPI             = engine.ServiceAPI
	SettingsAPI            = engine.SettingsAPI
)

// Domain model (internal/domain).
type (
	AcceptedLintWarning  = domain.AcceptedLintWarning
	AcceptedWarning      = domain.AcceptedWarning
	Alias                = domain.Alias
	AppConfig            = domain.AppConfig
	Assertion            = domain.Assertion
	AssertionResult      = domain.AssertionResult
	Auth                 = domain.Auth
	AuthType             = domain.AuthType
	Body                 = domain.Body
	CatalogChange        = domain.CatalogChange
	ContextBundle        = domain.ContextBundle
	ContextRequest       = domain.ContextRequest
	Diagnostic           = domain.Diagnostic
	Doc                  = domain.Doc
	DocContext           = domain.DocContext
	DocCoverage          = domain.DocCoverage
	DocRef               = domain.DocRef
	DocSearchResult      = domain.DocSearchResult
	DocSection           = domain.DocSection
	DocSource            = domain.DocSource
	EnvHint              = domain.EnvHint
	Environment          = domain.Environment
	ErrorInfo            = domain.ErrorInfo
	ErrorRef             = domain.ErrorRef
	Event                = domain.Event
	EventType            = domain.EventType
	Example              = domain.Example
	ExampleContext       = domain.ExampleContext
	ExampleExpect        = domain.ExampleExpect
	ExampleQuery         = domain.ExampleQuery
	ExampleScope         = domain.ExampleScope
	ExampleVerified      = domain.ExampleVerified
	ExplicitParams       = domain.ExplicitParams
	Field                = domain.Field
	Flow                 = domain.Flow
	FlowContext          = domain.FlowContext
	FlowSummary          = domain.FlowSummary
	HTTPBinding          = domain.HTTPBinding
	InputSpec            = domain.InputSpec
	LintWarning          = domain.LintWarning
	LocalCheckout        = domain.LocalCheckout
	Memory               = domain.Memory
	MemoryContext        = domain.MemoryContext
	MemoryQuery          = domain.MemoryQuery
	MemoryScope          = domain.MemoryScope
	MemorySource         = domain.MemorySource
	MemoryStatus         = domain.MemoryStatus
	MemoryType           = domain.MemoryType
	NamedSchema          = domain.NamedSchema
	OllamaModel          = domain.OllamaModel
	OllamaPullRequest    = domain.OllamaPullRequest
	OllamaStatus         = domain.OllamaStatus
	Operation            = domain.Operation
	OperationContext     = domain.OperationContext
	Param                = domain.Param
	ParamLocation        = domain.ParamLocation
	Poll                 = domain.Poll
	Protocol             = domain.Protocol
	Range                = domain.Range
	Redaction            = domain.Redaction
	RefKind              = domain.RefKind
	RefOverride          = domain.RefOverride
	Repeat               = domain.Repeat
	RepoChanges          = domain.RepoChanges
	RepoCommitResult     = domain.RepoCommitResult
	RepoDiff             = domain.RepoDiff
	RepoFileChange       = domain.RepoFileChange
	RepoServiceChanges   = domain.RepoServiceChanges
	RepoStatus           = domain.RepoStatus
	RequestExample       = domain.RequestExample
	RequestExampleSource = domain.RequestExampleSource
	RequestRecord        = domain.RequestRecord
	ResolvedSubject      = domain.ResolvedSubject
	Response             = domain.Response
	ResponseRecord       = domain.ResponseRecord
	Run                  = domain.Run
	RunContext           = domain.RunContext
	RunFilter            = domain.RunFilter
	RunStatus            = domain.RunStatus
	RunSummary           = domain.RunSummary
	SavedExample         = domain.SavedExample
	Schema               = domain.Schema
	SchemaKind           = domain.SchemaKind
	ScoredMemory         = domain.ScoredMemory
	SearchOptions        = domain.SearchOptions
	SearchResult         = domain.SearchResult
	SecurityRequirement  = domain.SecurityRequirement
	Selector             = domain.Selector
	SemanticIndexEvent   = domain.SemanticIndexEvent
	SemanticKindCount    = domain.SemanticKindCount
	SemanticProbe        = domain.SemanticProbe
	SemanticPullEvent    = domain.SemanticPullEvent
	SemanticSettings     = domain.SemanticSettings
	SemanticState        = domain.SemanticState
	SemanticStatus       = domain.SemanticStatus
	SemanticTestResult   = domain.SemanticTestResult
	Service              = domain.Service
	ServiceBinding       = domain.ServiceBinding
	ServiceEnv           = domain.ServiceEnv
	ServiceMetadata      = domain.ServiceMetadata
	ServiceRef           = domain.ServiceRef
	Severity             = domain.Severity
	Source               = domain.Source
	SourceKind           = domain.SourceKind
	SourceLoc            = domain.SourceLoc
	SourceOwner          = domain.SourceOwner
	Step                 = domain.Step
	StepArtifact         = domain.StepArtifact
	StepResult           = domain.StepResult
	StepStatus           = domain.StepStatus
	Subject              = domain.Subject
	SyncStatus           = domain.SyncStatus
	Task                 = domain.Task
	TaskCoverage         = domain.TaskCoverage
	TaskMatch            = domain.TaskMatch
	TaskTarget           = domain.TaskTarget
	TaskTest             = domain.TaskTest
	Tier                 = domain.Tier
	Timings              = domain.Timings
	Transport            = domain.Transport
	UIAction             = domain.UIAction
	UIStep               = domain.UIStep
	ValidationResult     = domain.ValidationResult
	Workspace            = domain.Workspace
)

// Call guard (internal/runner).
type (
	// Call describes one outbound HTTP request a run is about to send.
	Call = runner.Call
	// CallResult is what came back (or the transport error).
	CallResult = runner.CallResult
	// CallGuard lets an embedder check and amend every outbound call.
	CallGuard = runner.CallGuard
)

// SecretStore holds named secrets (internal/env).
type SecretStore = env.SecretStore

// Structured errors (internal/errs).
type (
	// Code is a stable, machine-readable error code.
	Code = errs.Code
	// Error is Sapien's structured error.
	Error = errs.Error
)
