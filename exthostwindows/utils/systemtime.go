// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package utils

import (
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	procSetSystemTime  = kernel32.NewProc("SetSystemTime")
	procGetTickCount64 = kernel32.NewProc("GetTickCount64")
)

// ShiftSystemTime moves the system clock by the given offset.
func ShiftSystemTime(offset time.Duration) error {
	return SetSystemTime(time.Now().Add(offset))
}

// TickCount is the time since the host started. It also counts while the host sleeps, and unlike the clock nothing
// sets it, so the difference of two tick counts of the same boot is the real time that passed.
func TickCount() time.Duration {
	ms, _, _ := procGetTickCount64.Call()
	return time.Duration(ms) * time.Millisecond
}

// SetSystemTime sets the system clock.
func SetSystemTime(at time.Time) error {
	if err := enablePrivilege("SeSystemtimePrivilege"); err != nil {
		return fmt.Errorf("failed to enable the privilege to change the system time: %w", err)
	}

	t := at.UTC()
	st := windows.Systemtime{
		Year:         uint16(t.Year()),
		Month:        uint16(t.Month()),
		DayOfWeek:    uint16(t.Weekday()),
		Day:          uint16(t.Day()),
		Hour:         uint16(t.Hour()),
		Minute:       uint16(t.Minute()),
		Second:       uint16(t.Second()),
		Milliseconds: uint16(t.Nanosecond() / int(time.Millisecond)),
	}
	if r, _, err := procSetSystemTime.Call(uintptr(unsafe.Pointer(&st))); r == 0 {
		return fmt.Errorf("SetSystemTime failed: %w", err)
	}
	return nil
}

func enablePrivilege(name string) error {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer func() { _ = token.Close() }()

	var luid windows.LUID
	if err := windows.LookupPrivilegeValue(nil, windows.StringToUTF16Ptr(name), &luid); err != nil {
		return err
	}

	privileges := windows.Tokenprivileges{PrivilegeCount: 1}
	privileges.Privileges[0] = windows.LUIDAndAttributes{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED}
	return windows.AdjustTokenPrivileges(token, false, &privileges, 0, nil, nil)
}
