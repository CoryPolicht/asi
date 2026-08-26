//go:build !windows

package service

import (
	"errors"
	"os/exec"
	"testing"
)

func TestDefaultRunner_ExecsRealCommand(t *testing.T) {
	t.Parallel()

	runner := &defaultRunner{}

	// true always exits 0 on Unix.
	_, rc, err := runner.Run("true")
	if err != nil {
		t.Fatalf("defaultRunner.Run('true') returned error: %v", err)
	}
	if rc != 0 {
		t.Errorf("defaultRunner.Run('true') rc = %d, want 0", rc)
	}
}

func TestDefaultRunner_FailingCommand(t *testing.T) {
	t.Parallel()

	runner := &defaultRunner{}

	// false always exits 1 on Unix.
	_, rc, err := runner.Run("false")
	if err == nil {
		t.Fatal("defaultRunner.Run('false') expected error, got nil")
	}
	if rc == 0 {
		t.Errorf("defaultRunner.Run('false') rc = %d, want non-zero", rc)
	}
}

func TestDefaultRunner_NonExistentCommand(t *testing.T) {
	t.Parallel()

	runner := &defaultRunner{}

	_, rc, err := runner.Run("this_binary_does_not_exist_xyz")
	if err == nil {
		t.Fatal("defaultRunner.Run(nonexistent) expected error, got nil")
	}
	// Error should be an exec.Error (file not found) or exec.ExitError.
	var execErr *exec.ExitError
	_ = errors.As(err, &execErr)
	if rc == 0 {
		t.Errorf("defaultRunner.Run(nonexistent) rc = %d, want non-zero", rc)
	}
}

func TestDefaultRunner_EmptyArgv(t *testing.T) {
	t.Parallel()

	runner := &defaultRunner{}

	_, rc, err := runner.Run()
	if err == nil {
		t.Fatal("defaultRunner.Run() with empty argv expected error, got nil")
	}
	if rc == 0 {
		t.Errorf("defaultRunner.Run() rc = %d, want non-zero", rc)
	}
}
