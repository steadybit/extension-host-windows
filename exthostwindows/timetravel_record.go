// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package exthostwindows

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/steadybit/extension-host-windows/exthostwindows/utils"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// timeTravelKeyPath holds the record of the applied time travel. It is written before the clock is changed and removed
// once the clock is reverted, so a record found at startup is a time travel of this extension that was never reverted,
// e.g. because the extension crashed. Keys under HKLM\SOFTWARE can only be written by administrators.
var timeTravelKeyPath = `SOFTWARE\Steadybit GmbH\WindowsHostExtension\TimeTravel`

// sameBootKey is a volatile subkey of the record. Windows drops it at reboot, and with it the tick count of the record
// can no longer be compared.
const sameBootKey = "SameBoot"

const resyncTimeout = 30 * time.Second

// timeTravelLock serializes the starts and stops of time travels with the revert at startup, which runs in the
// background.
var timeTravelLock sync.Mutex

var (
	setSystemTime = utils.SetSystemTime
	// tickCount is the time since the host started. It also counts while the host sleeps, and unlike the clock nothing
	// sets it, so the difference of two tick counts of the same boot is the real time that passed.
	tickCount          = windows.DurationSinceBoot
	timeServiceRunning = func() (bool, error) { return utils.ServiceRunning(timeServiceName) }
	resyncTime         = func(ctx context.Context) ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, resyncTimeout)
		defer cancel()
		return exec.CommandContext(ctx, utils.SystemExecutable("w32tm.exe"), "/resync").CombinedOutput()
	}
)

type timeTravelRecord struct {
	ExecutionId uuid.UUID
	Offset      time.Duration
	// RealTime is the clock just before it was shifted, and Tick the tick count at that moment.
	RealTime time.Time
	Tick     time.Duration
	// StoppedTimeService is whether the time travel stopped the running time service.
	StoppedTimeService bool
}

func saveTimeTravelRecord(r timeTravelRecord) error {
	key, _, err := registry.CreateKey(registry.LOCAL_MACHINE, timeTravelKeyPath, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer func() { _ = key.Close() }()

	stoppedTimeService := uint32(0)
	if r.StoppedTimeService {
		stoppedTimeService = 1
	}
	return errors.Join(
		key.SetStringValue("ExecutionId", r.ExecutionId.String()),
		key.SetQWordValue("Offset", uint64(r.Offset)),
		key.SetQWordValue("RealTime", uint64(r.RealTime.UnixNano())),
		key.SetQWordValue("Tick", uint64(r.Tick)),
		key.SetDWordValue("StoppedTimeService", stoppedTimeService),
		createVolatileKey(key, sameBootKey),
	)
}

// loadTimeTravelRecord returns the record, or nil if there is none, and whether the host has not restarted since it
// was written.
func loadTimeTravelRecord() (*timeTravelRecord, bool, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, timeTravelKeyPath, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = key.Close() }()

	r, err := readTimeTravelRecord(key)
	if err != nil {
		// The record is complete before the clock changes, so an incomplete one belongs to a time travel that changed
		// nothing, e.g. because the extension crashed while writing it.
		log.Warn().Err(err).Msg("Removing an incomplete record of a time travel")
		return nil, false, deleteTimeTravelRecord()
	}

	sameBoot, err := registry.OpenKey(key, sameBootKey, registry.QUERY_VALUE)
	if err == nil {
		_ = sameBoot.Close()
	}
	return r, err == nil, nil
}

func readTimeTravelRecord(key registry.Key) (*timeTravelRecord, error) {
	executionId, _, err := key.GetStringValue("ExecutionId")
	if err != nil {
		return nil, err
	}
	r := timeTravelRecord{}
	if r.ExecutionId, err = uuid.Parse(executionId); err != nil {
		return nil, err
	}
	offset, _, offsetErr := key.GetIntegerValue("Offset")
	realTime, _, realTimeErr := key.GetIntegerValue("RealTime")
	tick, _, tickErr := key.GetIntegerValue("Tick")
	stoppedTimeService, _, stoppedErr := key.GetIntegerValue("StoppedTimeService")
	if err := errors.Join(offsetErr, realTimeErr, tickErr, stoppedErr); err != nil {
		return nil, err
	}
	r.Offset = time.Duration(offset)
	r.RealTime = time.Unix(0, int64(realTime))
	r.Tick = time.Duration(tick)
	r.StoppedTimeService = stoppedTimeService == 1
	return &r, nil
}

func deleteTimeTravelRecord() error {
	for _, path := range []string{timeTravelKeyPath + `\` + sameBootKey, timeTravelKeyPath} {
		if err := registry.DeleteKey(registry.LOCAL_MACHINE, path); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
	}
	return nil
}

var procRegCreateKeyExW = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegCreateKeyExW")

const regOptionVolatile = 1

// createVolatileKey creates a subkey that Windows does not keep across a reboot. registry.CreateKey only creates keys
// that are kept.
func createVolatileKey(parent registry.Key, name string) error {
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	var key windows.Handle
	var disposition uint32
	r, _, _ := procRegCreateKeyExW.Call(uintptr(parent), uintptr(unsafe.Pointer(namePtr)), 0, 0, regOptionVolatile,
		uintptr(registry.QUERY_VALUE), 0, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&disposition)))
	if r != 0 {
		return fmt.Errorf("failed to create the volatile key %s: %w", name, syscall.Errno(r))
	}
	return windows.RegCloseKey(key)
}

// revertTimeTravel sets the clock to the real time, starts the time service again if the time travel stopped it and
// removes the record. On the same boot the real time follows from the tick count, whatever corrected the clock in the
// meantime, so a revert can be repeated. After a reboot only the time service can correct the clock. The record is
// kept if anything fails, so the next stop or startup tries again.
func revertTimeTravel(ctx context.Context, r timeTravelRecord, sameBoot bool) error {
	var errs []error
	clockSet := false
	if sameBoot {
		if err := setSystemTime(r.RealTime.Add(tickCount() - r.Tick)); err != nil {
			errs = append(errs, fmt.Errorf("failed to set the clock back: %w", err))
		} else {
			clockSet = true
		}
	} else {
		log.Warn().Str("executionId", r.ExecutionId.String()).Msg("The host restarted during the time travel, so only the time service can correct the clock")
	}

	if r.StoppedTimeService {
		if err := startTimeService(); err != nil {
			errs = append(errs, fmt.Errorf("failed to start the time service again: %w", err))
		}
	}

	running, err := timeServiceRunning()
	switch {
	case err != nil && clockSet:
		log.Warn().Err(err).Msg("Failed to check the time service, skipping the resynchronization")
	case err != nil:
		errs = append(errs, fmt.Errorf("failed to check the time service: %w", err))
	case running:
		output, err := resyncTime(ctx)
		switch {
		case err == nil:
			log.Info().Msgf("Resynchronized the time: %s", output)
		case clockSet:
			log.Warn().Err(err).Msgf("Failed to resynchronize the time: %s", output)
		default:
			errs = append(errs, fmt.Errorf("failed to resynchronize the time: %w: %s", err, output))
		}
	case !clockSet:
		errs = append(errs, errors.New("cannot correct the clock: the host restarted during the time travel and the time service is not running"))
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return deleteTimeTravelRecord()
}

// RevertLeftoverTimeTravel reverts a time travel whose stop never ran, e.g. because the extension crashed.
func RevertLeftoverTimeTravel() {
	timeTravelLock.Lock()
	defer timeTravelLock.Unlock()
	record, sameBoot, err := loadTimeTravelRecord()
	if err != nil {
		log.Error().Err(err).Msg("Failed to read the record of a time travel")
		return
	}
	if record == nil {
		return
	}
	log.Warn().Str("executionId", record.ExecutionId.String()).Dur("offset", record.Offset).Bool("sameBoot", sameBoot).Msg("Found a time travel that was not reverted, reverting it")
	if err := revertTimeTravel(context.Background(), *record, sameBoot); err != nil {
		log.Error().Err(err).Msg("Failed to revert the time travel")
	}
}
