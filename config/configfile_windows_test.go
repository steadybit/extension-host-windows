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

var fromTheFile = []byte("STEADYBIT_TEST_CONFIG_FILE=from the file\r\n")

func writeConfigFile(t *testing.T, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.env")
	require.NoError(t, os.WriteFile(path, content, 0600))
	return path
}

// Files the test creates belong to the account running it, which is only trusted as a member of Administrators.
func requireAdministrator(t *testing.T) {
	t.Helper()
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("needs an elevated administrator")
	}
}

func TestLoadConfigFile_setsTheSettings(t *testing.T) {
	requireAdministrator(t)
	t.Setenv("STEADYBIT_TEST_CONFIG_FILE", "from the environment")
	path := writeConfigFile(t, []byte("\xEF\xBB\xBF# comment\r\nSTEADYBIT_TEST_CONFIG_FILE=from the file\r\n"))

	names, err := LoadConfigFile(path)

	require.NoError(t, err)
	assert.Equal(t, []string{"STEADYBIT_TEST_CONFIG_FILE"}, names)
	assert.Equal(t, "from the file", os.Getenv("STEADYBIT_TEST_CONFIG_FILE"))
}

func TestLoadConfigFile_missingFile(t *testing.T) {
	names, err := LoadConfigFile(filepath.Join(t.TempDir(), "config.env"))

	require.NoError(t, err)
	assert.Empty(t, names)
}

func TestLoadConfigFile_readsTheAnsiCodePage(t *testing.T) {
	requireAdministrator(t)
	if windows.GetACP() != 1252 {
		t.Skip("needs the Windows-1252 code page")
	}
	t.Setenv("STEADYBIT_TEST_CONFIG_FILE", "")
	path := writeConfigFile(t, []byte("STEADYBIT_TEST_CONFIG_FILE=gr\xFC\xDF\r\n"))

	_, err := LoadConfigFile(path)

	require.NoError(t, err)
	assert.Equal(t, "grüß", os.Getenv("STEADYBIT_TEST_CONFIG_FILE"))
}

func TestLoadConfigFile_rejectsAFileUsersMayChange(t *testing.T) {
	requireAdministrator(t)
	t.Setenv("STEADYBIT_TEST_CONFIG_FILE", "from the environment")
	path := writeConfigFile(t, fromTheFile)
	out, err := exec.Command("icacls.exe", path, "/grant", "*S-1-5-32-545:(M)").CombinedOutput()
	require.NoError(t, err, string(out))

	_, err = LoadConfigFile(path)

	assert.ErrorContains(t, err, "may be changed by")
	assert.Equal(t, "from the environment", os.Getenv("STEADYBIT_TEST_CONFIG_FILE"))
}

func TestLoadConfigFile_rejectsAFileOwnedByAUser(t *testing.T) {
	requireAdministrator(t)
	path := writeConfigFile(t, fromTheFile)
	// Everyone (S-1-1-0) stands in for an account that is not an administrator.
	out, err := exec.Command("icacls.exe", path, "/setowner", "*S-1-1-0").CombinedOutput()
	require.NoError(t, err, string(out))

	_, err = LoadConfigFile(path)

	assert.ErrorContains(t, err, "is owned by")
}

func TestLoadConfigFile_rejectsAHardLink(t *testing.T) {
	requireAdministrator(t)
	path := writeConfigFile(t, fromTheFile)
	require.NoError(t, os.Link(path, path+".link"))

	_, err := LoadConfigFile(path)

	assert.ErrorContains(t, err, "is a hard link")
}

func TestLoadConfigFile_rejectsASymbolicLink(t *testing.T) {
	requireAdministrator(t)
	target := writeConfigFile(t, fromTheFile)
	link := filepath.Join(t.TempDir(), "config.env")
	require.NoError(t, os.Symlink(target, link))

	_, err := LoadConfigFile(link)

	assert.ErrorContains(t, err, "is a link")
}
