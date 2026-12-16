// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package config

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:embed config.env
var configTemplate []byte

// The agent installer gives the parent folder the same access control list.
const dataDirectorySDDL = "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"

// Up to version 0.7.2 of the extension and 2.5.2 of the agent, the parent folder was created at runtime and inherits
// from ProgramData that users may add files and folders. They may not remove or rename what others added, though.
const parentWriteAccess = fileDeleteChild | windows.WRITE_DAC | windows.WRITE_OWNER | windows.DELETE |
	windows.GENERIC_ALL

// PrepareDataDirectory creates DataDirectory so that only SYSTEM and administrators may change what is in it, or checks
// that the existing one is like that, as the extension runs as SYSTEM and reads config.env and writes its log there.
// The installer leaves the folder alone, as Windows Installer would follow a link a user created at its path before the
// installation. It also writes a config.env template if there is none and removes the logs of version 0.7.2 and before.
func PrepareDataDirectory() error {
	return prepareDataDirectory(DataDirectory)
}

func prepareDataDirectory(dataDirectory string) error {
	parent := filepath.Dir(dataDirectory)
	if err := ensureDirectory(parent, parentWriteAccess); err != nil {
		return err
	}
	if err := ensureDirectory(dataDirectory, writeAccess); err != nil {
		return err
	}

	template, err := os.OpenFile(filepath.Join(dataDirectory, "config.env"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0666)
	if err == nil {
		_, err = template.Write(configTemplate)
		err = errors.Join(err, template.Close())
	}
	if err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}

	legacyLogs, _ := filepath.Glob(filepath.Join(parent, "extension-host-windows*.log"))
	for _, legacyLog := range legacyLogs {
		_ = os.Remove(legacyLog)
	}
	return nil
}

// ensureDirectory creates the folder with dataDirectorySDDL. An existing one is accepted if no one but SYSTEM and
// administrators owns it or has any of the given access rights.
func ensureDirectory(path string, access windows.ACCESS_MASK) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString(dataDirectorySDDL)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	err = windows.CreateDirectory(name, &sa)
	if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if err != nil {
			return &os.PathError{Op: "mkdir", Path: path, Err: err}
		}
		return nil
	}

	handle, err := windows.CreateFile(name, windows.READ_CONTROL,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return &os.PathError{Op: "open", Path: path, Err: err}
	}
	defer func() { _ = windows.CloseHandle(handle) }()

	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return &os.PathError{Op: "inspect", Path: path, Err: err}
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return fmt.Errorf("%s is no folder", path)
	}
	if err := checkTrusted(handle, access); err != nil {
		return untrusted(path, err)
	}
	return nil
}
