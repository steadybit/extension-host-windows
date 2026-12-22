// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package config

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const testKey = `SOFTWARE\Steadybit GmbH\extension-host-windows-test`

func TestLoadSettings_setsEveryValue(t *testing.T) {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, testKey, registry.SET_VALUE)
	require.NoError(t, err)
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, testKey) })
	require.NoError(t, key.SetStringValue("STEADYBIT_EXTENSION_TEST_PORT", "8086"))
	require.NoError(t, key.SetExpandStringValue("STEADYBIT_EXTENSION_TEST_LOG_LEVEL", "debug"))
	require.NoError(t, key.Close())
	t.Setenv("STEADYBIT_EXTENSION_TEST_PORT", "8085")
	t.Setenv("STEADYBIT_EXTENSION_TEST_LOG_LEVEL", "")

	require.NoError(t, loadSettings(registry.CURRENT_USER, testKey))

	assert.Equal(t, "8086", os.Getenv("STEADYBIT_EXTENSION_TEST_PORT"))
	assert.Equal(t, "debug", os.Getenv("STEADYBIT_EXTENSION_TEST_LOG_LEVEL"))
}

func TestLoadSettings_ignoresAMissingKey(t *testing.T) {
	assert.NoError(t, loadSettings(registry.CURRENT_USER, testKey+`\missing`))
}

func TestLoadSettings_rejectsANonStringValue(t *testing.T) {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, testKey, registry.SET_VALUE)
	require.NoError(t, err)
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, testKey) })
	require.NoError(t, key.SetDWordValue("STEADYBIT_EXTENSION_TEST_PORT", 8086))
	require.NoError(t, key.Close())

	assert.ErrorContains(t, loadSettings(registry.CURRENT_USER, testKey), "STEADYBIT_EXTENSION_TEST_PORT")
}

func TestWriteInstallerSettings(t *testing.T) {
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, testKey) })

	require.NoError(t, writeInstallerSettings(registry.CURRENT_USER, testKey, ""))
	assert.Equal(t, "8085", portIn(t), "fresh key")

	key, err := registry.OpenKey(registry.CURRENT_USER, testKey, registry.SET_VALUE)
	require.NoError(t, err)
	require.NoError(t, key.SetStringValue("STEADYBIT_EXTENSION_PORT", "8089"))
	require.NoError(t, key.SetStringValue("STEADYBIT_EXTENSION_HEALTH_PORT", "8082"))
	require.NoError(t, key.Close())

	require.NoError(t, writeInstallerSettings(registry.CURRENT_USER, testKey, ""))
	assert.Equal(t, "8089", portIn(t), "stored port kept")

	require.NoError(t, writeInstallerSettings(registry.CURRENT_USER, testKey, "8090"))
	assert.Equal(t, "8090", portIn(t), "passed port")

	key, err = registry.OpenKey(registry.CURRENT_USER, testKey, registry.QUERY_VALUE|windows.READ_CONTROL)
	require.NoError(t, err)
	defer key.Close()
	health, _, err := key.GetStringValue("STEADYBIT_EXTENSION_HEALTH_PORT")
	require.NoError(t, err)
	assert.Equal(t, "8082", health, "other values kept")
	sd, err := windows.GetSecurityInfo(windows.Handle(key), windows.SE_REGISTRY_KEY, windows.DACL_SECURITY_INFORMATION)
	require.NoError(t, err)
	assert.Regexp(t, `^D:PA?I?\(A;CI;KA;;;SY\)\(A;CI;KA;;;BA\)$`, sd.String())
}

func portIn(t *testing.T) string {
	key, err := registry.OpenKey(registry.CURRENT_USER, testKey, registry.QUERY_VALUE)
	require.NoError(t, err)
	defer key.Close()
	port, _, err := key.GetStringValue("STEADYBIT_EXTENSION_PORT")
	require.NoError(t, err)
	return port
}
