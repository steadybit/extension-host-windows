// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package exthostwindows

import (
	"os/exec"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/steadybit/extension-host-windows/exthostwindows/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStopAttackReportsAFailedToolInTheResult(t *testing.T) {
	executionId := uuid.New()
	require.NoError(t, runAttackProcess(executionId, exec.Command("cmd", "/c", "exit", "3")))
	t.Cleanup(func() { _ = utils.StopAttackProcesses(executionId, 0) })
	require.Eventually(t, func() bool {
		running, err := utils.AttackProcessesRunning(executionId)
		return err == nil && !running
	}, 10*time.Second, 50*time.Millisecond)

	result, err := stopAttack(executionId, "Canceled")

	require.NoError(t, err, "a failed tool must not fail the stop: the agent would retry it")
	require.NotNil(t, result.Error)
	assert.Equal(t, "cmd.exe failed before the attack ended", result.Error.Title)
	require.NotNil(t, result.Error.Detail)
	assert.Contains(t, *result.Error.Detail, "exit status 3")
}

func TestStopAttackOfARunningToolIsNoFailure(t *testing.T) {
	executionId := uuid.New()
	require.NoError(t, runAttackProcess(executionId, exec.Command("ping", "-n", "30", "127.0.0.1")))
	t.Cleanup(func() { _ = utils.StopAttackProcesses(executionId, 0) })

	result, err := stopAttack(executionId, "Canceled")

	require.NoError(t, err)
	assert.Nil(t, result.Error)
}

func TestStopAttackDoesNotRepeatAFailureReportedByStatus(t *testing.T) {
	executionId := uuid.New()
	require.NoError(t, runAttackProcess(executionId, exec.Command("cmd", "/c", "exit", "3")))
	t.Cleanup(func() { _ = utils.StopAttackProcesses(executionId, 0) })
	require.Eventually(t, func() bool {
		running, err := utils.AttackProcessesRunning(executionId)
		return err == nil && !running
	}, 10*time.Second, 50*time.Millisecond)

	status, err := attackStatus(executionId, "Completed")
	require.Error(t, err)
	assert.True(t, status.Completed)

	result, err := stopAttack(executionId, "Canceled")
	require.NoError(t, err)
	assert.Nil(t, result.Error)
}

func TestOutputTailCutsAtACharacterStart(t *testing.T) {
	assert.Equal(t, "short", outputTail("short"))

	// 502 bytes: the cut at byte 2 falls inside the first "ä".
	out := "x" + strings.Repeat("ä", attackOutputTail/2) + "y"
	tail := outputTail(out)
	assert.True(t, utf8.ValidString(tail))
	assert.Equal(t, "..."+strings.Repeat("ä", attackOutputTail/2-1)+"y", tail)
}
