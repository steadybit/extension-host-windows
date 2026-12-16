// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

func TestPrepareDataDirectory_createsTheFolder(t *testing.T) {
	requireAdministrator(t)
	parent := filepath.Join(t.TempDir(), "Steadybit GmbH")
	dataDirectory := filepath.Join(parent, "Extension")

	require.NoError(t, prepareDataDirectory(dataDirectory))
	require.NoError(t, os.WriteFile(filepath.Join(dataDirectory, "config.env"), []byte(fromTheFile), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(parent, "extension-host-windows-2026-01-01T00-00-00.000.log"), nil, 0600))
	require.NoError(t, prepareDataDirectory(dataDirectory))

	for _, folder := range []string{parent, dataDirectory} {
		sd, err := windows.GetNamedSecurityInfo(folder, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		require.NoError(t, err)
		assert.Equal(t, "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)", sd.String(), folder)
	}
	content, err := os.ReadFile(filepath.Join(dataDirectory, "config.env"))
	require.NoError(t, err)
	assert.Equal(t, fromTheFile, string(content), "keeps config.env")
	legacyLogs, _ := filepath.Glob(filepath.Join(parent, "*.log"))
	assert.Empty(t, legacyLogs)
}

func TestPrepareDataDirectory_writesTheTemplate(t *testing.T) {
	requireAdministrator(t)
	dataDirectory := filepath.Join(t.TempDir(), "Extension")

	require.NoError(t, prepareDataDirectory(dataDirectory))

	content, err := os.ReadFile(filepath.Join(dataDirectory, "config.env"))
	require.NoError(t, err)
	assert.Equal(t, configTemplate, content)
	assert.Empty(t, ParseConfigFile(string(content)))
}

func TestPrepareDataDirectory_rejectsAFolderUsersMayChange(t *testing.T) {
	requireAdministrator(t)
	dataDirectory := filepath.Join(t.TempDir(), "Extension")
	require.NoError(t, os.Mkdir(dataDirectory, 0700))
	out, err := exec.Command("icacls.exe", dataDirectory, "/grant", "*S-1-5-32-545:(OI)(CI)(M)").CombinedOutput()
	require.NoError(t, err, string(out))

	err = prepareDataDirectory(dataDirectory)

	assert.ErrorContains(t, err, "may be changed by")
	assert.NoFileExists(t, filepath.Join(dataDirectory, "config.env"))
}

func TestPrepareDataDirectory_rejectsAJunction(t *testing.T) {
	requireAdministrator(t)
	target := t.TempDir()
	dataDirectory := filepath.Join(t.TempDir(), "Extension")
	out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", dataDirectory, target).CombinedOutput()
	require.NoError(t, err, string(out))

	err = prepareDataDirectory(dataDirectory)

	assert.ErrorContains(t, err, "is a link")
	assert.NoFileExists(t, filepath.Join(target, "config.env"))
}
