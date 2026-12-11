// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package utils

import (
	"errors"
	"os/exec"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func startWatched(t *testing.T, executionId uuid.UUID, exitCode string) {
	t.Helper()
	cmd := exec.Command("cmd", "/c", "exit", exitCode)
	err := StartWatchedAttackProcess(executionId, cmd, func(waitErr error) error {
		if waitErr != nil {
			return errors.New("tool failed")
		}
		return nil
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = StopAttackProcesses(executionId, 0) })
}

func TestAttackFailureReportsAFailedProcessOnce(t *testing.T) {
	executionId := uuid.New()
	startWatched(t, executionId, "3")

	assert.EqualError(t, AttackFailure(executionId, 10*time.Second), "tool failed")
	assert.NoError(t, AttackFailure(executionId, 0))
}

func TestAttackFailureIsNilForASucceededProcess(t *testing.T) {
	executionId := uuid.New()
	startWatched(t, executionId, "0")

	assert.NoError(t, AttackFailure(executionId, 10*time.Second))
}

func TestAttackFailureIsGoneOnceTheAttackIsStopped(t *testing.T) {
	executionId := uuid.New()
	startWatched(t, executionId, "3")
	require.NoError(t, StopAttackProcesses(executionId, 0))

	assert.NoError(t, AttackFailure(executionId, 0))
}

func TestAttackFailureIsNilForAnUnwatchedProcess(t *testing.T) {
	executionId := uuid.New()
	cmd := exec.Command("cmd", "/c", "exit", "3")
	require.NoError(t, StartAttackProcess(executionId, cmd))
	t.Cleanup(func() { _ = StopAttackProcesses(executionId, 0) })
	_ = cmd.Wait()

	assert.NoError(t, AttackFailure(executionId, 0))
}

func TestAttackFailureKeepsTheFailureOfARunningProcess(t *testing.T) {
	executionId := uuid.New()
	cmd := exec.Command("cmd", "/c", "ping", "-n", "3", "127.0.0.1", ">nul", "&", "exit", "3")
	require.NoError(t, StartWatchedAttackProcess(executionId, cmd, func(waitErr error) error {
		if waitErr != nil {
			return errors.New("tool failed")
		}
		return nil
	}))
	t.Cleanup(func() { _ = StopAttackProcesses(executionId, 0) })

	assert.NoError(t, AttackFailure(executionId, 0))
	assert.EqualError(t, AttackFailure(executionId, 10*time.Second), "tool failed")
}

func TestPendingAttackFailureDoesNotTakeTheFailure(t *testing.T) {
	executionId := uuid.New()
	startWatched(t, executionId, "3")

	assert.EqualError(t, PendingAttackFailure(executionId, 10*time.Second), "tool failed")
	assert.EqualError(t, PendingAttackFailure(executionId, 0), "tool failed")
	assert.EqualError(t, AttackFailure(executionId, 0), "tool failed")
	assert.NoError(t, PendingAttackFailure(executionId, 0))
}

func TestASecondWatchedProcessIsRefused(t *testing.T) {
	executionId := uuid.New()
	startWatched(t, executionId, "0")

	err := StartWatchedAttackProcess(executionId, exec.Command("cmd", "/c", "exit", "0"), func(error) error { return nil })
	assert.Error(t, err)
}

func TestAttackFailureIsNilForAProcessEndedByAStop(t *testing.T) {
	executionId := uuid.New()
	cmd := exec.Command("ping", "-n", "30", "127.0.0.1")
	require.NoError(t, StartWatchedAttackProcess(executionId, cmd, func(waitErr error) error {
		if waitErr != nil {
			return errors.New("tool failed")
		}
		return nil
	}))
	t.Cleanup(func() { _ = StopAttackProcesses(executionId, 0) })

	// Terminated like StopAttackProcesses does, but the job stays registered, as after a stop that failed.
	job, err := lockAttackJob(executionId, false)
	require.NoError(t, err)
	job.markStopped()
	require.NoError(t, job.Stop(0))
	job.mu.Unlock()

	assert.NoError(t, PendingAttackFailure(executionId, 10*time.Second))
	assert.NoError(t, AttackFailure(executionId, 0))
}
