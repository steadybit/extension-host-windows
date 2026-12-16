// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

// LoadConfigFile sets the settings in path on the process environment, where they take precedence over system
// environment variables of the same name, and returns their names. A missing file is no error. The settings configure
// a service running as SYSTEM, so the file is only read if no one but SYSTEM and administrators can have written it.
func LoadConfigFile(path string) ([]string, error) {
	content, err := readTrusted(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var names []string
	for _, setting := range ParseConfigFile(content) {
		if err := os.Setenv(setting.Name, setting.Value); err != nil {
			return nil, fmt.Errorf("%s: cannot set %s: %w", path, setting.Name, err)
		}
		names = append(names, setting.Name)
	}
	return names, nil
}

func readTrusted(path string) (string, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	// Opening the link itself, and checking and reading through the same handle, so the file cannot be swapped
	// in between.
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return "", &os.PathError{Op: "open", Path: path, Err: err}
	}
	file := os.NewFile(uintptr(handle), path)
	defer func() { _ = file.Close() }()

	if err := checkTrusted(handle); err != nil {
		return "", fmt.Errorf("%s %w; only SYSTEM and administrators may own or change it", path, err)
	}

	content, err := io.ReadAll(file)
	if err != nil {
		return "", err
	}
	return decode(content)
}

const writeAccess = windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA | windows.WRITE_DAC | windows.WRITE_OWNER |
	windows.DELETE | windows.GENERIC_WRITE | windows.GENERIC_ALL

func checkTrusted(handle windows.Handle) error {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return fmt.Errorf("cannot be inspected: %w", err)
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errors.New("is a link")
	}
	if info.NumberOfLinks != 1 {
		return errors.New("is a hard link")
	}

	sd, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("cannot be inspected: %w", err)
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return errors.New("has no owner")
	}
	if !isTrusted(owner) {
		return fmt.Errorf("is owned by %s", describe(owner))
	}

	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("cannot be inspected: %w", err)
	}
	if dacl == nil {
		return errors.New("has no access control list, so everyone may change it")
	}
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return fmt.Errorf("cannot be inspected: %w", err)
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 ||
			ace.Mask&writeAccess == 0 {
			continue
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !isTrusted(sid) {
			return fmt.Errorf("may be changed by %s", describe(sid))
		}
	}
	return nil
}

func isTrusted(sid *windows.SID) bool {
	return sid.IsWellKnown(windows.WinLocalSystemSid) || sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) ||
		isAdministrator(sid)
}

var (
	netapi32                    = windows.NewLazySystemDLL("netapi32.dll")
	procNetLocalGroupGetMembers = netapi32.NewProc("NetLocalGroupGetMembers")
	procNetUserGetLocalGroups   = netapi32.NewProc("NetUserGetLocalGroups")
)

const (
	lgIncludeIndirect  = 1
	maxPreferredLength = 0xFFFFFFFF
)

// Files an elevated administrator creates belong to the administrator's own account, not to the Administrators
// group (the default since Windows Vista). Direct members come from the local account database. Only membership
// through a domain group, such as Domain Admins, needs a domain controller, which may not be reachable yet while
// Windows starts the service at boot.
func isAdministrator(sid *windows.SID) bool {
	administrators, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false
	}
	group, err := accountName(administrators)
	if err != nil {
		return false
	}
	return isDirectMember(group, sid) || isIndirectMember(sid)
}

func isDirectMember(group string, sid *windows.SID) bool {
	name, err := windows.UTF16PtrFromString(group)
	if err != nil {
		return false
	}
	var buffer *byte
	var read, total uint32
	status, _, _ := procNetLocalGroupGetMembers.Call(0, uintptr(unsafe.Pointer(name)), 0,
		uintptr(unsafe.Pointer(&buffer)), maxPreferredLength, uintptr(unsafe.Pointer(&read)),
		uintptr(unsafe.Pointer(&total)), 0)
	if status != 0 {
		return false
	}
	defer func() { _ = windows.NetApiBufferFree(buffer) }()

	// LOCALGROUP_MEMBERS_INFO_0 holds just the member's SID.
	for _, member := range unsafe.Slice((**windows.SID)(unsafe.Pointer(buffer)), read) {
		if windows.EqualSid(member, sid) {
			return true
		}
	}
	return false
}

func isIndirectMember(sid *windows.SID) bool {
	account, err := accountName(sid)
	if err != nil {
		return false
	}
	name, err := windows.UTF16PtrFromString(account)
	if err != nil {
		return false
	}
	var buffer *byte
	var read, total uint32
	status, _, _ := procNetUserGetLocalGroups.Call(0, uintptr(unsafe.Pointer(name)), 0, lgIncludeIndirect,
		uintptr(unsafe.Pointer(&buffer)), maxPreferredLength, uintptr(unsafe.Pointer(&read)),
		uintptr(unsafe.Pointer(&total)))
	if status != 0 {
		return false
	}
	defer func() { _ = windows.NetApiBufferFree(buffer) }()

	// LOCALGROUP_USERS_INFO_0 holds just the group name. Group names are localized, so compare SIDs.
	for _, group := range unsafe.Slice((**uint16)(unsafe.Pointer(buffer)), read) {
		groupSid, _, _, err := windows.LookupSID("", windows.UTF16PtrToString(group))
		if err == nil && groupSid.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
			return true
		}
	}
	return false
}

func accountName(sid *windows.SID) (string, error) {
	account, domain, _, err := sid.LookupAccount("")
	if err != nil {
		return "", err
	}
	if domain == "" {
		return account, nil
	}
	return domain + `\` + account, nil
}

func describe(sid *windows.SID) string {
	name, err := accountName(sid)
	if err != nil {
		return sid.String()
	}
	return fmt.Sprintf("%s (%s)", name, sid)
}

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// decode reads UTF-8. A file without a BOM whose bytes are not valid UTF-8 is read in the ANSI code page instead:
// Windows PowerShell's Set-Content and Notepad before Windows 10 1903 save files that way.
func decode(content []byte) (string, error) {
	if bytes.HasPrefix(content, utf8BOM) {
		return string(content[len(utf8BOM):]), nil
	}
	if utf8.Valid(content) {
		return string(content), nil
	}

	// An ANSI code page never needs more UTF-16 code units than bytes.
	acp := windows.GetACP()
	wide := make([]uint16, len(content))
	n, err := windows.MultiByteToWideChar(acp, 0, &content[0], int32(len(content)), &wide[0], int32(len(wide)))
	if err != nil {
		return "", fmt.Errorf("cannot decode code page %d: %w", acp, err)
	}
	return windows.UTF16ToString(wide[:n]), nil
}
