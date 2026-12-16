// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package config

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf16"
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
	// Opening the link itself, and checking and reading through the same handle without sharing it for writing, so
	// the file can neither be swapped nor changed in between.
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return "", &os.PathError{Op: "open", Path: path, Err: err}
	}
	file := os.NewFile(uintptr(handle), path)
	defer func() { _ = file.Close() }()

	if err := checkTrusted(handle, writeAccess); err != nil {
		return "", untrusted(path, err)
	}

	content, err := io.ReadAll(file)
	if err != nil {
		return "", err
	}
	text, err := decode(content)
	if err != nil {
		return "", fmt.Errorf("%s %w", path, err)
	}
	return text, nil
}

func untrusted(path string, err error) error {
	return fmt.Errorf("%s %w; only SYSTEM and administrators may own or change it", path, err)
}

const (
	fileDeleteChild = 0x40
	// For a folder, FILE_WRITE_DATA and FILE_APPEND_DATA allow adding files and folders.
	writeAccess = windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA | fileDeleteChild | windows.WRITE_DAC |
		windows.WRITE_OWNER | windows.DELETE | windows.GENERIC_WRITE | windows.GENERIC_ALL

	accessAllowedObjectAceType         = 5
	accessAllowedCallbackAceType       = 9
	accessAllowedCallbackObjectAceType = 11
)

// checkTrusted checks that the file or folder is no link and that no one but SYSTEM and administrators owns it or has
// any of the given access rights.
func checkTrusted(handle windows.Handle, access windows.ACCESS_MASK) error {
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
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 || ace.Mask&access == 0 {
			continue
		}
		switch ace.Header.AceType {
		// A callback (conditional) entry has the same layout, and its condition may hold.
		case windows.ACCESS_ALLOWED_ACE_TYPE, accessAllowedCallbackAceType:
			sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
			if !isTrusted(sid) {
				return fmt.Errorf("may be changed by %s", describe(sid))
			}
		case accessAllowedObjectAceType, accessAllowedCallbackObjectAceType:
			return errors.New("has an object access rule, which is not checked")
		}
	}
	return nil
}

func isTrusted(sid *windows.SID) bool {
	return sid.IsWellKnown(windows.WinLocalSystemSid) || sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) ||
		isAdministrator(sid)
}

var procNetLocalGroupGetMembers = windows.NewLazySystemDLL("netapi32.dll").NewProc("NetLocalGroupGetMembers")

const maxPreferredLength = 0xFFFFFFFF

// Files an elevated administrator creates belong to the administrator's own account, not to the Administrators
// group (the default since Windows Vista). Only direct members of the group are trusted: they come from the local
// account database, while membership through a domain group, such as Domain Admins, needs a domain controller, which
// may not be reachable yet while Windows starts the service at boot.
func isAdministrator(sid *windows.SID) bool {
	administrators, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false
	}
	// The group name without "BUILTIN\", which is localized.
	group, _, _, err := administrators.LookupAccount("")
	if err != nil {
		return false
	}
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

// decode reads UTF-8 and, with a BOM, UTF-16. A file without a BOM whose bytes are not valid UTF-8 is read in the ANSI
// code page instead: Windows PowerShell's Set-Content and Notepad before Windows 10 1903 save files that way.
func decode(content []byte) (string, error) {
	text, err := decodeText(content)
	if err == nil && strings.ContainsRune(text, 0) {
		err = errors.New("has mixed encodings: Windows PowerShell's >> appends UTF-16; save it as UTF-8")
	}
	return text, err
}

func decodeText(content []byte) (string, error) {
	switch {
	case bytes.HasPrefix(content, []byte{0xEF, 0xBB, 0xBF}):
		return string(content[3:]), nil
	case bytes.HasPrefix(content, []byte{0xFF, 0xFE}):
		return decodeUTF16(content[2:], binary.LittleEndian), nil
	case bytes.HasPrefix(content, []byte{0xFE, 0xFF}):
		return decodeUTF16(content[2:], binary.BigEndian), nil
	case utf8.Valid(content):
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

func decodeUTF16(content []byte, order binary.ByteOrder) string {
	units := make([]uint16, len(content)/2)
	for i := range units {
		units[i] = order.Uint16(content[2*i:])
	}
	return string(utf16.Decode(units))
}
