// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package utils

import (
	"os"

	"golang.org/x/sys/windows"
)

// CreateDeleteOnCloseFile creates a new file that Windows deletes once the last handle to it is closed. Windows closes
// the handles of a process when it ends, so the file is also deleted when the processes holding it are killed or crash.
// Handles passed on to a child process, e.g. as its stdout, keep the file until the child has ended as well.
func CreateDeleteOnCloseFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|windows.O_FILE_FLAG_DELETE_ON_CLOSE, 0o600)
}
