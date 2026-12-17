// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package config

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
