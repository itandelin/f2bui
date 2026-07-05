package command

import (
	"context"
	"fmt"
	"os/exec"
	"sync"
)

type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

type Invocation struct {
	Name string
	Args []string
}

type Runner interface {
	Run(ctx context.Context, name string, args ...string) (Result, error)
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, name string, args ...string) (Result, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	stdout, err := cmd.Output()
	result := Result{Stdout: string(stdout)}
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			result.Stderr = string(exitErr.Stderr)
			result.ExitCode = exitErr.ExitCode()
		}
		return result, fmt.Errorf("%s %v failed: %w", name, args, err)
	}
	return result, nil
}

type FakeRunner struct {
	mu       sync.Mutex
	commands []Invocation
	queued   []queuedResult
}

type queuedResult struct {
	result Result
	err    error
}

func NewFakeRunner() *FakeRunner {
	return &FakeRunner{}
}

func (r *FakeRunner) Queue(result Result, err ...error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var queuedErr error
	if len(err) > 0 {
		queuedErr = err[0]
	}
	r.queued = append(r.queued, queuedResult{result: result, err: queuedErr})
}

func (r *FakeRunner) Run(_ context.Context, name string, args ...string) (Result, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.commands = append(r.commands, Invocation{Name: name, Args: append([]string(nil), args...)})
	if len(r.queued) == 0 {
		return Result{}, nil
	}
	next := r.queued[0]
	r.queued = r.queued[1:]
	return next.result, next.err
}

func (r *FakeRunner) Commands() []Invocation {
	r.mu.Lock()
	defer r.mu.Unlock()
	commands := make([]Invocation, len(r.commands))
	copy(commands, r.commands)
	return commands
}
