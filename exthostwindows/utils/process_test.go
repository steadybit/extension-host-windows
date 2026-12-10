// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2025 Steadybit GmbH

package utils

import (
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/mitchellh/go-ps"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestStopProcesses(t *testing.T) {
	cmd := exec.Command("ping", "-n", "30", "127.0.0.1")
	err := cmd.Start()
	require.NoError(t, err)

	ids := FindProcessIds("PING")
	require.Len(t, ids, 1)
	require.Equal(t, cmd.Process.Pid, ids[0])

	err = StopProcesses(ids, true)
	require.NoError(t, err)

	p, err := ps.FindProcess(cmd.Process.Pid)
	require.NoError(t, err)
	require.Nil(t, p)
}

func TestStopProcesses_NoPids(t *testing.T) {
	require.NoError(t, StopProcesses(nil, true))
	require.NoError(t, StopProcesses([]int{}, false))
}

func TestStopProcesses_NonExistingProcess(t *testing.T) {
	// pids on Windows are multiples of 4, so this pid can never exist
	require.NoError(t, StopProcesses([]int{999_999_997}, false))
}

func TestStopProcesses_Graceful(t *testing.T) {
	cmd := exec.Command("ping", "-n", "30", "127.0.0.1")
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	err := StopProcesses([]int{cmd.Process.Pid}, false)
	require.ErrorContains(t, err, fmt.Sprintf("process %d (PING.EXE) did not close gracefully (taskkill: ", cmd.Process.Pid))
	require.ErrorContains(t, err, "Disable \"Graceful\" to stop them forcibly.")

	p, err := ps.FindProcess(cmd.Process.Pid)
	require.NoError(t, err)
	require.NotNil(t, p, "a failed graceful stop must leave the process running")
}

func TestStopProcesses_GracefulWithoutAccess(t *testing.T) {
	// The System process can't be terminated, so a forced stop would not help either.
	err := StopProcesses([]int{4}, false)
	require.ErrorContains(t, err, "process 4")
	require.NotContains(t, err.Error(), "Disable \"Graceful\"")
}

func TestDecodeConsoleOutput(t *testing.T) {
	// "é" in the OEM code pages 437 and 850 of English and Western European Windows
	assert.Equal(t, "arrêté", decodeConsoleOutput([]byte{'a', 'r', 'r', 0x88, 't', 0x82}))
	assert.Equal(t, "", decodeConsoleOutput(nil))
}

func TestFindProcessIds_ByPid(t *testing.T) {
	require.Equal(t, []int{1234}, FindProcessIds("1234"))
}

func TestFindProcessIds_NoMatch(t *testing.T) {
	require.Empty(t, FindProcessIds("steadybit-process-which-does-not-exist"))
}

func TestIsProcessNotFound(t *testing.T) {
	require.False(t, isProcessNotFound(errors.New("some error")))

	err := exec.Command("cmd", "/c", "exit 128").Run()
	require.True(t, isProcessNotFound(err))

	err = exec.Command("cmd", "/c", "exit 1").Run()
	require.False(t, isProcessNotFound(err))
}

func TestMain(m *testing.M) {
	switch os.Getenv("STOP_PROCESSES_HELPER") {
	case "parent":
		// like `caddy start`: wait for the child and exit with it. Freeing the touched memory keeps the parent exiting
		// long enough to be terminated in the meantime.
		memory := make([]byte, 512<<20)
		for i := 0; i < len(memory); i += 4096 {
			memory[i] = 1
		}
		_ = helperCommand("child").Run()
		runtime.KeepAlive(memory)
		os.Exit(0)
	case "child":
		time.Sleep(time.Minute)
		os.Exit(0)
	case "job-parent":
		// like the extension: join the job, start an attack process and exit without stopping it.
		if err := KillChildProcessesOnExit(); err != nil {
			panic(err)
		}
		child := helperCommand("child")
		if err := child.Start(); err != nil {
			panic(err)
		}
		fmt.Println(child.Process.Pid)
		os.Exit(0)
	case "hold-file":
		// like the extension during a disk fill: hold the fill file until killed.
		file, err := CreateDeleteOnCloseFile(os.Getenv("HOLD_FILE_PATH"))
		if err != nil {
			panic(err)
		}
		if err := file.Truncate(10 << 20); err != nil {
			panic(err)
		}
		fmt.Println("holding")
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// helperCommand runs this test binary as the given TestMain helper process.
func helperCommand(role string) *exec.Cmd {
	self, _ := os.Executable()
	cmd := exec.Command(self, "-test.run=^$")
	cmd.Env = append(os.Environ(), "STOP_PROCESSES_HELPER="+role)
	return cmd
}

func TestStopProcesses_ParentExitingAfterChild(t *testing.T) {
	for i := 0; i < 20; i++ {
		parent := helperCommand("parent")
		require.NoError(t, parent.Start())
		t.Cleanup(func() { _ = parent.Process.Kill(); _, _ = parent.Process.Wait() })

		var child int
		require.Eventually(t, func() bool {
			processes, err := ps.Processes()
			require.NoError(t, err)
			for _, p := range processes {
				if p.PPid() == parent.Process.Pid {
					child = p.Pid()
					return true
				}
			}
			return false
		}, 5*time.Second, 10*time.Millisecond)

		// the parent starts exiting as soon as the child is killed, terminating it then fails with access denied
		require.NoError(t, StopProcesses([]int{child, parent.Process.Pid}, true))
	}
}

func TestKillChildProcessesOnExit(t *testing.T) {
	out, err := helperCommand("job-parent").Output()
	require.NoError(t, err)
	child, err := strconv.Atoi(strings.TrimSpace(string(out)))
	require.NoError(t, err)

	// Waited for through a handle: polling the pid could see another process that reused it.
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(child))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return
	}
	require.NoError(t, err)
	defer func() { _ = windows.CloseHandle(h) }()
	event, err := windows.WaitForSingleObject(h, 10_000)
	require.NoError(t, err)
	require.Equal(t, uint32(windows.WAIT_OBJECT_0), event, "the child must end with the process that started it")
}

func TestStopAttackProcesses(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	t.Cleanup(func() { _ = StopAttackProcesses(a, 0); _ = StopAttackProcesses(b, 0) })
	// cmd starts ping as a grandchild, which the stop has to end too.
	attackA := exec.Command("cmd.exe", "/c", "ping -n 30 127.0.0.1 > nul")
	require.NoError(t, StartAttackProcess(a, attackA))
	attackB := exec.Command("ping", "-n", "30", "127.0.0.1")
	require.NoError(t, StartAttackProcess(b, attackB))
	require.Eventually(t, func() bool { return len(FindProcessIds("PING")) == 2 }, 10*time.Second, 50*time.Millisecond)

	require.NoError(t, StopAttackProcesses(a, 0))
	_ = attackA.Wait()

	require.Equal(t, []int{attackB.Process.Pid}, FindProcessIds("PING"), "the grandchild must end with the attack, the other attack must keep running")

	require.NoError(t, StopAttackProcesses(b, 0))
	_ = attackB.Wait()
	require.Empty(t, FindProcessIds("PING"))
}

func TestConcurrentStopsOfAnAttack(t *testing.T) {
	executionId := uuid.New()
	attack := exec.Command("ping", "-n", "30", "127.0.0.1")
	require.NoError(t, StartAttackProcess(executionId, attack))

	// e.g. a retried stop while the first one still waits for the processes to exit
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- StopAttackProcesses(executionId, time.Second) }()
	}
	require.NoError(t, <-errs)
	require.NoError(t, <-errs)
	_ = attack.Wait()

	pids, err := AttackProcessIds(executionId)
	require.NoError(t, err)
	require.Empty(t, pids)
}
