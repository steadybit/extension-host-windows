// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package exthostwindows

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/steadybit/action-kit/go/action_kit_api/v2"
	"github.com/steadybit/extension-host-windows/exthostwindows/utils"
	"github.com/steadybit/extension-kit"
	"github.com/steadybit/extension-kit/extutil"
)

// attackExit is closed once the process of an attack has ended, err is its failure, if any.
type attackExit struct {
	done chan struct{}
	err  error
}

// attackExits holds the attackExit of each running attack by its execution id, so status and stop can report a
// process that failed on its own.
var attackExits sync.Map

const attackOutputTail = 500

// runAttackProcess starts cmd in the job of the attack, see utils.StartAttackProcess, and logs its output once it ends.
func runAttackProcess(executionId uuid.UUID, cmd *exec.Cmd) error {
	log.Info().Msgf("Running command: %s, %s.", cmd.Path, cmd.Args)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := utils.StartAttackProcess(executionId, cmd); err != nil {
		return err
	}
	exit := &attackExit{done: make(chan struct{})}
	attackExits.Store(executionId, exit)
	go func() {
		// Also ends with an error when the attack is stopped and its processes are terminated.
		err := cmd.Wait()
		log.Info().Err(err).Str("output", output.String()).Msgf("%s ended", cmd.Path)
		if err != nil {
			out := output.String()
			if len(out) > attackOutputTail {
				out = "..." + out[len(out)-attackOutputTail:]
			}
			exit.err = extension_kit.ToError(fmt.Sprintf("%s failed before the attack ended.", filepath.Base(cmd.Path)), fmt.Errorf("%w, output: %s", err, out))
		}
		close(exit.done)
	}()
	return nil
}

// takeAttackFailure removes the attackExit of the attack and returns its failure, waiting up to wait for the process
// to be reaped.
func takeAttackFailure(executionId uuid.UUID, wait time.Duration) error {
	value, ok := attackExits.LoadAndDelete(executionId)
	if !ok {
		return nil
	}
	exit := value.(*attackExit)
	if wait > 0 {
		select {
		case <-exit.done:
		case <-time.After(wait):
		}
	}
	select {
	case <-exit.done:
		return exit.err
	default:
		return nil
	}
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
	if err := takeAttackFailure(executionId, 2*time.Second); err != nil {
		return &action_kit_api.StatusResult{Completed: true}, err
	}
	return &action_kit_api.StatusResult{Completed: true, Messages: infoMessage(completedMessage)}, nil
}

func stopAttack(executionId uuid.UUID, stoppedMessage string) (*action_kit_api.StopResult, error) {
	// Taken before stopping: terminating the processes makes them end with an error, too.
	failure := takeAttackFailure(executionId, 0)
	if err := utils.StopAttackProcesses(executionId, 0); err != nil {
		return nil, err
	}
	if failure != nil {
		return nil, failure
	}
	return &action_kit_api.StopResult{Messages: infoMessage(stoppedMessage)}, nil
}

func infoMessage(message string) *action_kit_api.Messages {
	return &action_kit_api.Messages{{Level: extutil.Ptr(action_kit_api.Info), Message: message}}
}
