// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package utils

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/mitchellh/go-ps"
	"github.com/rs/zerolog/log"
	"github.com/steadybit/extension-kit/extutil"
	"golang.org/x/sys/windows"
)

func StopProcesses(pids []int, force bool) error {
	if len(pids) == 0 {
		return nil
	}

	errs := make([]string, 0)
	hint := false
	for _, pid := range pids {
		log.Info().Int("pid", pid).Msg("Stopping process")
		if err := stopProcessWindows(pid, force); err != nil {
			errs = append(errs, err.Error())
			hint = hint || errors.As(err, new(forcibleStopError))
		}
	}
	if len(errs) > 0 {
		msg := "failed to stop processes: " + strings.Join(errs, ", ")
		if hint {
			msg += ". " + gracefulStopHint
		}
		return errors.New(msg)
	}
	return nil
}

// forcibleStopError is a failed graceful stop of a process that a forced stop can end. taskkill's reason is localized
// and can't be matched, so whether the extension may terminate the process decides.
type forcibleStopError struct{ error }

const gracefulStopHint = "A graceful stop asks a process to close through its window, so it does not work for processes " +
	"without one, such as Windows services and IIS. Disable \"Graceful\" to stop them forcibly."

func stopProcessWindows(pid int, force bool) error {
	if force {
		return terminateProcess(pid)
	}

	// use absolute path to resolve untrusted search path issue reported  by Sonar
	taskkill, err := exec.LookPath("taskkill.exe")
	if err != nil {
		return fmt.Errorf("fail to find taskkill.exe: %w", err)
	}
	output, err := exec.Command(taskkill, "/pid", fmt.Sprintf("%d", pid)).CombinedOutput()
	if err != nil {
		if isProcessNotFound(err) {
			log.Debug().Int("pid", pid).Msg("Process already exited")
			return nil
		}
		reason := strings.TrimRight(strings.Join(strings.Fields(decodeConsoleOutput(output)), " "), ".")
		if reason == "" {
			reason = err.Error()
		}
		err = fmt.Errorf("process %d%s did not close gracefully (taskkill: %s)", pid, processName(pid), reason)
		if canTerminate(pid) {
			return forcibleStopError{err}
		}
		return err
	}
	return nil
}

func canTerminate(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return false
	}
	_ = windows.CloseHandle(h)
	return true
}

// decodeConsoleOutput decodes the redirected output of a console tool, which is in the OEM code page, not UTF-8.
func decodeConsoleOutput(output []byte) string {
	const oemCodePage = 1 // CP_OEMCP
	if len(output) == 0 {
		return ""
	}
	n, err := windows.MultiByteToWideChar(oemCodePage, 0, &output[0], int32(len(output)), nil, 0)
	if err != nil {
		return strings.ToValidUTF8(string(output), "?")
	}
	text := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(oemCodePage, 0, &output[0], int32(len(output)), &text[0], n); err != nil {
		return strings.ToValidUTF8(string(output), "?")
	}
	return windows.UTF16ToString(text)
}

func processName(pid int) string {
	if p, err := ps.FindProcess(pid); err == nil && p != nil {
		return fmt.Sprintf(" (%s)", p.Executable())
	}
	return ""
}

const terminateWaitTimeout = 5 * time.Second

// terminateProcess kills the process directly; starting taskkill.exe /F for the same effect takes up to a second.
func terminateProcess(pid int) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		log.Debug().Int("pid", pid).Msg("process already exited")
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to open process %d: %w", pid, err)
	}
	defer func() { _ = windows.CloseHandle(h) }()

	terminateErr := windows.TerminateProcess(h, 1)
	exited, _ := windows.WaitForSingleObject(h, uint32(terminateWaitTimeout.Milliseconds()))
	// TerminateProcess fails with access denied for a process that is already exiting, e.g. the parent of a
	// process stopped just before that exits on its own.
	if terminateErr != nil && exited != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("failed to force kill process %d: %w", pid, terminateErr)
	}
	return nil
}

func isProcessNotFound(err error) bool {
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && exitErr.ExitCode() == 128
}

// FindProcessIds returns the given pid, or the pids of all processes whose executable name contains processOrPid.
func FindProcessIds(processOrPid string) []int {
	pid := extutil.ToInt(processOrPid)
	if pid > 0 {
		return []int{pid}
	}

	var pids []int
	processes, err := ps.Processes()
	if err != nil {
		log.Error().Err(err).Msg("Failed to list processes")
		return nil
	}
	for _, process := range processes {
		if strings.Contains(strings.TrimSpace(process.Executable()), processOrPid) {
			pids = append(pids, process.Pid())
		}
	}
	return pids
}
