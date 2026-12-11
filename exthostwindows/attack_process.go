// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package exthostwindows

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/steadybit/action-kit/go/action_kit_api/v2"
	"github.com/steadybit/extension-host-windows/exthostwindows/utils"
	"github.com/steadybit/extension-kit"
	"github.com/steadybit/extension-kit/extutil"
)

const attackOutputTail = 500

// runAttackProcess starts cmd in the job of the attack, see utils.StartWatchedAttackProcess, and logs its output once
// it ends. A failure of cmd is reported by attackStatus and stopAttack.
func runAttackProcess(executionId uuid.UUID, cmd *exec.Cmd) error {
	log.Info().Msgf("Running command: %s, %s.", cmd.Path, cmd.Args)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	return utils.StartWatchedAttackProcess(executionId, cmd, func(err error) error {
		// Also ends with an error when the attack is stopped and its processes are terminated.
		log.Info().Err(err).Str("output", output.String()).Msgf("%s ended", cmd.Path)
		if err == nil {
			return nil
		}
		return extension_kit.ToError(fmt.Sprintf("%s failed before the attack ended", filepath.Base(cmd.Path)), fmt.Errorf("%w, output: %s", err, outputTail(output.String())))
	})
}

// outputTail is the end of out, at most attackOutputTail bytes, cut at the start of a character.
func outputTail(out string) string {
	if len(out) <= attackOutputTail {
		return out
	}
	cut := len(out) - attackOutputTail
	for cut < len(out) && !utf8.RuneStart(out[cut]) {
		cut++
	}
	return "..." + out[cut:]
}

// attackStatus reports the attack as completed once all processes it started have exited.
func attackStatus(executionId uuid.UUID, completedMessage string) (*action_kit_api.StatusResult, error) {
	running, err := utils.AttackProcessesRunning(executionId)
	if err != nil {
		return nil, err
	}
	if running {
		return &action_kit_api.StatusResult{Completed: false}, nil
	}
	if err := utils.AttackFailure(executionId, 2*time.Second); err != nil {
		return &action_kit_api.StatusResult{Completed: true}, err
	}
	return &action_kit_api.StatusResult{Completed: true, Messages: infoMessage(completedMessage)}, nil
}

func stopAttack(executionId uuid.UUID, stoppedMessage string) (*action_kit_api.StopResult, error) {
	// Only a process that ended before the stop can have failed: terminating it makes it end with an error, too. The
	// failure is not taken, so a retried stop still finds it; once the stop succeeded, the attack is gone.
	var failure *extension_kit.ExtensionError
	if running, err := utils.AttackProcessesRunning(executionId); err == nil && !running {
		failure = extension_kit.AsExtensionError(utils.PendingAttackFailure(executionId, 2*time.Second), "Failed to stop action.")
	}
	if err := utils.StopAttackProcesses(executionId, 0); err != nil {
		if failure != nil {
			detail := ""
			if failure.Detail != nil {
				detail = *failure.Detail + "; "
			}
			return nil, extension_kit.ToError(failure.Title, fmt.Errorf("%sstopping the attack also failed: %w", detail, err))
		}
		return nil, err
	}
	if failure != nil {
		// In the result, not as an error: the agent retries a stop that answers with an error. A result is remembered
		// and answers the retry.
		return &action_kit_api.StopResult{Error: &action_kit_api.ActionKitError{Title: failure.Title, Detail: failure.Detail}}, nil
	}
	return &action_kit_api.StopResult{Messages: infoMessage(stoppedMessage)}, nil
}

func infoMessage(message string) *action_kit_api.Messages {
	return &action_kit_api.Messages{{Level: extutil.Ptr(action_kit_api.Info), Message: message}}
}
