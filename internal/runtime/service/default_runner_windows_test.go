//go:build windows

package service

import (
	"errors"
	"os/exec"
	"testing"
)

func TestDefaultRunner_ExecsRealCommand(t *testing.T) {
	t.Parallel()

	runner := &defaultRunner{}

	// cmd /c exit 0 always succeeds on Windows.
	_, rc, err := runner.Run("cmd", "/c", "exit", "0")
	if err != nil {
		t.Fatalf("defaultRunner.Run('cmd', '/c', 'exit', '0') returned error: %v", err)
	}
	if rc != 0 {
		t.Errorf("defaultRunner.Run('cmd', '/c', 'exit', '0') rc = %d, want 0", rc)
	}
}

func TestDefaultRunner_FailingCommand(t *testing.T) {
	t.Parallel()

	runner := &defaultRunner{}

	// cmd /c exit 1 always fails on Windows.
	_, rc, err := runner.Run("cmd", "/c", "exit", "1")
	if err == nil {
		t.Fatal("defaultRunner.Run('cmd', '/c', 'exit', '1') expected error, got nil")
	}
	if rc == 0 {
		t.Errorf("defaultRunner.Run('cmd', '/c', 'exit', '1') rc = %d, want non-zero", rc)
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
