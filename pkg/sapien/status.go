package sapien

import "github.com/gs-sinha/sapien/internal/domain"

// Run statuses.
const (
	RunQueued    RunStatus = domain.RunQueued
	RunRunning   RunStatus = domain.RunRunning
	RunPassed    RunStatus = domain.RunPassed
	RunFailed    RunStatus = domain.RunFailed
	RunErrored   RunStatus = domain.RunErrored
	RunCancelled RunStatus = domain.RunCancelled
)

// Step statuses.
const (
	StepPending    StepStatus = domain.StepPending
	StepResolving  StepStatus = domain.StepResolving
	StepRequesting StepStatus = domain.StepRequesting
	StepPolling    StepStatus = domain.StepPolling
	StepAsserting  StepStatus = domain.StepAsserting
	StepPassed     StepStatus = domain.StepPassed
	StepFailed     StepStatus = domain.StepFailed
	StepErrored    StepStatus = domain.StepErrored
	StepSkipped    StepStatus = domain.StepSkipped
	StepCancelled  StepStatus = domain.StepCancelled
)
