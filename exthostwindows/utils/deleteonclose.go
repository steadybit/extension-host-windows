// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package utils

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// CreateDeleteOnCloseFile creates a new file that Windows deletes once the last handle to it is closed. Windows closes
// the handles of a process when it ends, so the file is also deleted when the processes holding it are killed or crash.
// Handles passed on to a child process, e.g. as its stdout, keep the file until the child has ended as well.
func CreateDeleteOnCloseFile(path string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name,
		windows.GENERIC_WRITE|windows.DELETE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.CREATE_NEW,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_DELETE_ON_CLOSE,
		0)
	if err != nil {
		return nil, fmt.Errorf("failed to create %s: %w", path, err)
	}
	return os.NewFile(uintptr(h), path), nil
}
