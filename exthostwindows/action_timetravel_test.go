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
				Offset:        1 * time.Second,
				DisableNtp:    true,
				OffsetApplied: false,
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
				assert.Equal(t, tt.wantedState.OffsetApplied, state.OffsetApplied)
				assert.Equal(t, tt.wantedState.Offset, state.Offset)
				assert.Equal(t, tt.wantedState.DisableNtp, state.DisableNtp)
			}
		})
	}
}

// timeTravelFakes replaces the clock, the tick count and the time service with fakes, and the record with one under a key
// of the test.
type timeTravelFakes struct {
	calls       []string
	clock       time.Time
	tick        time.Duration
	running     bool
	shiftErr    error
	resyncErr   error
	setTimeArgs []time.Time
}

func newTimeTravelFakes(t *testing.T) *timeTravelFakes {
	f := &timeTravelFakes{clock: time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC), tick: time.Hour, running: true}
	replace(t, &timeTravelKeyPath, `SOFTWARE\Steadybit GmbH\WindowsHostExtension\TimeTravelTest-`+uuid.NewString())
	t.Cleanup(func() { _ = deleteTimeTravelRecord() })
	replace(t, &stopTimeService, func() error { f.calls = append(f.calls, "stop service"); f.running = false; return nil })
	replace(t, &startTimeService, func() error { f.calls = append(f.calls, "start service"); f.running = true; return nil })
	replace(t, &timeServiceRunning, func() (bool, error) { return f.running, nil })
	replace(t, &shiftSystemTime, func(offset time.Duration) error {
		f.calls = append(f.calls, "shift")
		if f.shiftErr != nil {
			return f.shiftErr
		}
		f.clock = f.clock.Add(offset)
		return nil
	})
	replace(t, &setSystemTime, func(at time.Time) error {
		f.calls = append(f.calls, "set time")
		f.setTimeArgs = append(f.setTimeArgs, at)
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

func TestActionTimeTravel_StopRestoresTheRealTime(t *testing.T) {
	f := newTimeTravelFakes(t)
	action := &timeTravelAction{}
	state := TimeTravelActionState{ExecutionId: uuid.New(), Offset: time.Hour, DisableNtp: true}

	_, err := action.Start(context.Background(), &state)
	require.NoError(t, err)
	assert.Equal(t, []string{"stop service", "shift"}, f.calls)
	assert.True(t, state.OffsetApplied)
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
	assert.Equal(t, record.RealTime.Add(30*time.Second), f.setTimeArgs[0])

	record, _, err = loadTimeTravelRecord()
	require.NoError(t, err)
	assert.Nil(t, record, "the record must be removed")

	f.calls = nil
	_, err = action.Stop(context.Background(), &state)
	require.NoError(t, err)
	assert.Empty(t, f.calls, "a repeated stop must not change the clock again")
}

func TestActionTimeTravel_LeavesAStoppedTimeServiceStopped(t *testing.T) {
	f := newTimeTravelFakes(t)
	f.running = false
	action := &timeTravelAction{}
	state := TimeTravelActionState{ExecutionId: uuid.New(), Offset: time.Hour, DisableNtp: true}

	_, err := action.Start(context.Background(), &state)
	require.NoError(t, err)
	_, err = action.Stop(context.Background(), &state)
	require.NoError(t, err)
	assert.Equal(t, []string{"shift", "set time"}, f.calls)
}

func TestActionTimeTravel_StopOfAnotherExecutionKeepsTheTimeTravel(t *testing.T) {
	f := newTimeTravelFakes(t)
	action := &timeTravelAction{}
	state := TimeTravelActionState{ExecutionId: uuid.New(), Offset: time.Hour}
	_, err := action.Start(context.Background(), &state)
	require.NoError(t, err)

	other := TimeTravelActionState{ExecutionId: uuid.New(), Offset: time.Hour}
	_, err = action.Start(context.Background(), &other)
	assert.ErrorContains(t, err, "another time travel by "+state.ExecutionId.String()+" is still applied")
	_, err = action.Stop(context.Background(), &other)
	require.NoError(t, err)

	assert.Equal(t, []string{"shift"}, f.calls)
	record, _, err := loadTimeTravelRecord()
	require.NoError(t, err)
	assert.NotNil(t, record)
}

func TestRevertLeftoverTimeTravel(t *testing.T) {
	t.Run("same boot", func(t *testing.T) {
		f := newTimeTravelFakes(t)
		_, err := (&timeTravelAction{}).Start(context.Background(), &TimeTravelActionState{ExecutionId: uuid.New(), Offset: time.Hour, DisableNtp: true})
		require.NoError(t, err)
		record, _, err := loadTimeTravelRecord()
		require.NoError(t, err)

		// The extension crashed and starts again 2 minutes later.
		f.tick += 2 * time.Minute
		f.calls = nil
		RevertLeftoverTimeTravel()

		assert.Equal(t, []string{"set time", "start service", "resync"}, f.calls)
		assert.Equal(t, record.RealTime.Add(2*time.Minute), f.clock)
		record, _, err = loadTimeTravelRecord()
		require.NoError(t, err)
		assert.Nil(t, record)
	})

	t.Run("after a reboot", func(t *testing.T) {
		f := newTimeTravelFakes(t)
		_, err := (&timeTravelAction{}).Start(context.Background(), &TimeTravelActionState{ExecutionId: uuid.New(), Offset: time.Hour, DisableNtp: true})
		require.NoError(t, err)
		require.NoError(t, registry.DeleteKey(registry.LOCAL_MACHINE, timeTravelKeyPath+`\`+sameBootKey), "stands in for the reboot")

		f.resyncErr = errors.New("no time source")
		f.calls = nil
		RevertLeftoverTimeTravel()
		assert.Equal(t, []string{"start service", "resync"}, f.calls, "the tick count of another boot must not set the clock")
		record, _, err := loadTimeTravelRecord()
		require.NoError(t, err)
		assert.NotNil(t, record, "the record must be kept to try again")

		f.resyncErr = nil
		f.calls = nil
		RevertLeftoverTimeTravel()
		assert.Equal(t, []string{"start service", "resync"}, f.calls)
		record, _, err = loadTimeTravelRecord()
		require.NoError(t, err)
		assert.Nil(t, record)
	})
}

func TestActionTimeTravel_Start_failedShiftUnblocksNtp(t *testing.T) {
	f := newTimeTravelFakes(t)
	f.shiftErr = errors.New("privilege not held")

	state := TimeTravelActionState{ExecutionId: uuid.New(), Offset: time.Hour, DisableNtp: true}
	_, err := (&timeTravelAction{}).Start(context.Background(), &state)

	assert.ErrorContains(t, err, "privilege not held")
	assert.Equal(t, []string{"stop service", "shift", "set time", "start service", "resync"}, f.calls)
	assert.False(t, state.OffsetApplied)
	record, _, err := loadTimeTravelRecord()
	require.NoError(t, err)
	assert.Nil(t, record)
}
