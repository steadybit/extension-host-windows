// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package config

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows/registry"
)

// SettingsKey is written by the installer and only writable by SYSTEM and administrators.
const SettingsKey = `SOFTWARE\Steadybit GmbH\SteadybitWindowsHostExtension\Environment`

// LoadSettings sets every value of HKLM\SettingsKey as an environment variable, so it must run before anything reads
// the configuration. A missing key is fine, e.g. for an extension started outside the installer.
func LoadSettings() error {
	return loadSettings(registry.LOCAL_MACHINE, SettingsKey)
}

func loadSettings(root registry.Key, path string) error {
	key, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to open the settings key %s: %w", path, err)
	}
	defer key.Close()

	names, err := key.ReadValueNames(0)
	if err != nil {
		return fmt.Errorf("failed to read the settings key %s: %w", path, err)
	}
	for _, name := range names {
		value, _, err := key.GetStringValue(name)
		if err != nil {
			return fmt.Errorf("failed to read %s from the settings key %s, it must be a string value: %w", name, path, err)
		}
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}
	return nil
}
