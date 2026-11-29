// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package exthostwindows

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/steadybit/action-kit/go/action_kit_api/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows/registry"
)

func TestActionTimeTravel_Prepare(t *testing.T) {
	osHostname = func() (string, error) {
		return "myhostname", nil
	}
	tests := []struct {
		name        string
		requestBody action_kit_api.PrepareActionRequestBody
		wantedError string
		wantedState *TimeTravelActionState
	}{
		{
			name: "Should return config",
			requestBody: action_kit_api.PrepareActionRequestBody{
				Config: map[string]any{
					"action":     "prepare",
					"duration":   "1000",
					"offset":     "1000",
					"disableNtp": "true",
				},
				ExecutionId: uuid.New(),
				Target: new(action_kit_api.Target{
					Attributes: map[string][]string{
						"host.hostname": {"myhostname"},
					},
				}),
			},

			wantedState: &TimeTravelActionState{
				Offset:     1 * time.Second,
				DisableNtp: true,
			},
		}, {
			name: "Should return error too low duration",
			requestBody: action_kit_api.PrepareActionRequestBody{
				Config: map[string]any{
					"action":     "prepare",
					"duration":   "0",
					"offset":     "999",
					"disableNtp": "true",
				},
				ExecutionId: uuid.New(),
				Target: new(action_kit_api.Target{
					Attributes: map[string][]string{
						"host.hostname": {"myhostname"},
					},
				}),
			},

			wantedError: "Duration must be greater / equal than 1s",
		},
	}
	action := NewTimetravelAction()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			//Given
			state := TimeTravelActionState{}
			request := tt.requestBody
			//When
			result, err := action.Prepare(context.Background(), &state, request)

			//Then
			if tt.wantedError != "" {
				if err != nil {
					assert.EqualError(t, err, tt.wantedError)
				} else if result != nil && result.Error != nil {
					assert.Equal(t, tt.wantedError, result.Error.Title)
				} else {
					assert.Fail(t, "Expected error but no error or result with error was returned")
				}
			}
			if tt.wantedState != nil {
				assert.NoError(t, err)
				assert.Equal(t, tt.wantedState.Offset, state.Offset)
				assert.Equal(t, tt.wantedState.DisableNtp, state.DisableNtp)
			}
		})
	}
}

// timeTravelFakes replaces the clock, the tick count and the time service with fakes, and the record with one under a key
// of the test.
type timeTravelFakes struct {
	calls      []string
	clock      time.Time
	tick       time.Duration
	running    bool
	setTimeErr error
	startErr   error
	resyncErr  error
}

func newTimeTravelFakes(t *testing.T) *timeTravelFakes {
	f := &timeTravelFakes{clock: time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC), tick: time.Hour, running: true}
	replace(t, &timeTravelKeyPath, `SOFTWARE\Steadybit GmbH\WindowsHostExtension\TimeTravelTest-`+uuid.NewString())
	replace(t, &leftoverChecked, false)
	t.Cleanup(func() { _ = deleteTimeTravelRecord() })
	replace(t, &stopTimeService, func() error { f.calls = append(f.calls, "stop service"); f.running = false; return nil })
	replace(t, &startTimeService, func() error {
		f.calls = append(f.calls, "start service")
		if err := f.startErr; err != nil {
			f.startErr = nil
			return err
		}
		f.running = true
		return nil
	})
	replace(t, &timeServiceRunning, func() (bool, error) { return f.running, nil })
	replace(t, &setSystemTime, func(at time.Time) error {
		f.calls = append(f.calls, "set time")
		if err := f.setTimeErr; err != nil {
			f.setTimeErr = nil
			return err
		}
		f.clock = at
		return nil
	})
	replace(t, &tickCount, func() time.Duration { return f.tick })
	replace(t, &resyncTime, func(context.Context) ([]byte, error) {
		f.calls = append(f.calls, "resync")
		return nil, f.resyncErr
	})
	return f
}

func replace[T any](t *testing.T, target *T, value T) {
	previous := *target
	*target = value
	t.Cleanup(func() { *target = previous })
}

func newTimeTravelState() TimeTravelActionState {
	return TimeTravelActionState{ExecutionId: uuid.New(), Offset: time.Hour, DisableNtp: true}
}

func currentRecord(t *testing.T) *timeTravelRecord {
	record, _, err := loadTimeTravelRecord()
	require.NoError(t, err)
	return record
}

func TestActionTimeTravel_StopRestoresTheRealTime(t *testing.T) {
	f := newTimeTravelFakes(t)
	action := &timeTravelAction{}
	state := newTimeTravelState()

	_, err := action.Start(context.Background(), &state)
	require.NoError(t, err)
	assert.Equal(t, []string{"stop service", "set time"}, f.calls)
	record, sameBoot, err := loadTimeTravelRecord()
	require.NoError(t, err)
	require.NotNil(t, record)
	assert.True(t, sameBoot)
	assert.True(t, record.StoppedTimeService)

	// 30 s pass; whatever happened to the clock meanwhile, the real time follows from the tick count.
	f.tick += 30 * time.Second
	f.calls = nil
	_, err = action.Stop(context.Background(), &state)
	require.NoError(t, err)
	assert.Equal(t, []string{"set time", "start service", "resync"}, f.calls)
	assert.Equal(t, record.RealTime.Add(30*time.Second), f.clock)
	assert.Nil(t, currentRecord(t), "the record must be removed")

	f.calls = nil
	_, err = action.Stop(context.Background(), &state)
	require.NoError(t, err)
	assert.Empty(t, f.calls, "a repeated stop must not change the clock again")
}

func TestActionTimeTravel_LeavesAStoppedTimeServiceStopped(t *testing.T) {
	f := newTimeTravelFakes(t)
	f.running = false
	action := &timeTravelAction{}
	state := newTimeTravelState()

	_, err := action.Start(context.Background(), &state)
	require.NoError(t, err)
	_, err = action.Stop(context.Background(), &state)
	require.NoError(t, err)
	assert.Equal(t, []string{"set time", "set time"}, f.calls)
}

func TestActionTimeTravel_StopOfAnotherExecutionKeepsTheTimeTravel(t *testing.T) {
	f := newTimeTravelFakes(t)
	action := &timeTravelAction{}
	state := newTimeTravelState()
	state.DisableNtp = false
	_, err := action.Start(context.Background(), &state)
	require.NoError(t, err)

	other := newTimeTravelState()
	_, err = action.Start(context.Background(), &other)
	assert.ErrorContains(t, err, "another time travel by "+state.ExecutionId.String()+" is still applied")
	_, err = action.Stop(context.Background(), &other)
	require.NoError(t, err)

	assert.Equal(t, []string{"set time"}, f.calls)
	assert.NotNil(t, currentRecord(t))
}

func TestRevertLeftoverTimeTravel(t *testing.T) {
	t.Run("same boot", func(t *testing.T) {
		f := newTimeTravelFakes(t)
		state := newTimeTravelState()
		_, err := (&timeTravelAction{}).Start(context.Background(), &state)
		require.NoError(t, err)
		record := currentRecord(t)

		// The extension crashed and starts again 2 minutes later.
		f.tick += 2 * time.Minute
		f.calls = nil
		leftoverChecked = false // the extension starts again
		RevertLeftoverTimeTravel()

		assert.Equal(t, []string{"set time", "start service", "resync"}, f.calls)
		assert.Equal(t, record.RealTime.Add(2*time.Minute), f.clock)
		assert.Nil(t, currentRecord(t))
	})

	t.Run("after a reboot", func(t *testing.T) {
		f := newTimeTravelFakes(t)
		state := newTimeTravelState()
		_, err := (&timeTravelAction{}).Start(context.Background(), &state)
		require.NoError(t, err)
		require.NoError(t, registry.DeleteKey(registry.LOCAL_MACHINE, timeTravelKeyPath+`\`+sameBootKey), "stands in for the reboot")

		f.resyncErr = errors.New("no time source")
		f.calls = nil
		leftoverChecked = false // the extension starts again
		RevertLeftoverTimeTravel()
		assert.Equal(t, []string{"start service", "resync"}, f.calls, "the tick count of another boot must not set the clock")
		assert.Nil(t, currentRecord(t), "the running time service corrects the clock by itself, nothing is left to retry")
	})
}

func TestActionTimeTravel_StartRetriesAFailedRevert(t *testing.T) {
	f := newTimeTravelFakes(t)
	action := &timeTravelAction{}
	first := newTimeTravelState()
	_, err := action.Start(context.Background(), &first)
	require.NoError(t, err)

	f.startErr = errors.New("service start timed out")
	_, err = action.Stop(context.Background(), &first)
	require.ErrorContains(t, err, "service start timed out")
	require.True(t, currentRecord(t).Reverting)

	f.calls = nil
	second := newTimeTravelState()
	_, err = action.Start(context.Background(), &second)
	require.NoError(t, err)
	assert.Equal(t, []string{"set time", "start service", "resync", "stop service", "set time"}, f.calls)
	assert.Equal(t, second.ExecutionId, currentRecord(t).ExecutionId)
}

func TestActionTimeTravel_StartRevertsATimeTravelFromBeforeAReboot(t *testing.T) {
	f := newTimeTravelFakes(t)
	old := newTimeTravelState()
	_, err := (&timeTravelAction{}).Start(context.Background(), &old)
	require.NoError(t, err)
	require.NoError(t, registry.DeleteKey(registry.LOCAL_MACHINE, timeTravelKeyPath+`\`+sameBootKey), "stands in for the reboot")

	f.calls = nil
	state := newTimeTravelState()
	_, err = (&timeTravelAction{}).Start(context.Background(), &state)
	require.NoError(t, err)
	assert.Equal(t, []string{"start service", "resync", "stop service", "set time"}, f.calls)
	assert.Equal(t, state.ExecutionId, currentRecord(t).ExecutionId)
}

func TestRevertLeftoverTimeTravel_KeepsATimeTravelStartedBeforeIt(t *testing.T) {
	f := newTimeTravelFakes(t)
	state := newTimeTravelState()
	_, err := (&timeTravelAction{}).Start(context.Background(), &state)
	require.NoError(t, err)

	f.calls = nil
	RevertLeftoverTimeTravel()
	assert.Empty(t, f.calls)
	assert.Equal(t, state.ExecutionId, currentRecord(t).ExecutionId)
}

func TestLoadTimeTravelRecord_RemovesAnIncompleteRecord(t *testing.T) {
	newTimeTravelFakes(t)
	// e.g. the extension crashed between creating the key and writing its values
	key, _, err := registry.CreateKey(registry.LOCAL_MACHINE, timeTravelKeyPath, registry.ALL_ACCESS)
	require.NoError(t, err)
	require.NoError(t, key.SetStringValue("ExecutionId", uuid.NewString()))
	require.NoError(t, key.Close())

	assert.Nil(t, currentRecord(t))
	_, err = registry.OpenKey(registry.LOCAL_MACHINE, timeTravelKeyPath, registry.QUERY_VALUE)
	assert.ErrorIs(t, err, registry.ErrNotExist)
}

func TestActionTimeTravel_Start_failedShiftUnblocksNtp(t *testing.T) {
	f := newTimeTravelFakes(t)
	f.setTimeErr = errors.New("privilege not held")

	state := newTimeTravelState()
	_, err := (&timeTravelAction{}).Start(context.Background(), &state)

	assert.ErrorContains(t, err, "privilege not held")
	assert.Equal(t, []string{"stop service", "set time", "set time", "start service", "resync"}, f.calls)
	assert.Nil(t, currentRecord(t))
}
