// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package config

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// SettingsKey is written by the installer and only readable by SYSTEM and administrators.
const SettingsKey = `SOFTWARE\Steadybit GmbH\SteadybitWindowsHostExtension\Environment`

const (
	settingsSddl = "D:P(A;CI;KA;;;SY)(A;CI;KA;;;BA)"
	portName     = "STEADYBIT_EXTENSION_PORT"
	defaultPort  = "8085"
)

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

// WriteInstallerSettings stores the port in HKLM\SettingsKey: the one passed to the installer, else the one already
// stored, else 8085. Other values are left alone. The installer runs it as SYSTEM: an installer started by double-click
// reads with the user's limited token even after the UAC prompt, and the key is readable by SYSTEM and administrators
// only.
func WriteInstallerSettings(port string) error {
	return writeInstallerSettings(registry.LOCAL_MACHINE, SettingsKey, port)
}

func writeInstallerSettings(root registry.Key, path, port string) error {
	key, _, err := registry.CreateKey(root, path, registry.QUERY_VALUE|registry.SET_VALUE|windows.WRITE_DAC)
	if err != nil {
		return fmt.Errorf("failed to create the settings key %s: %w", path, err)
	}
	defer key.Close()

	sd, err := windows.SecurityDescriptorFromString(settingsSddl)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	// A new key inherits BUILTIN\Users read access from HKLM\SOFTWARE, and the settings may hold secrets.
	err = windows.SetSecurityInfo(windows.Handle(key), windows.SE_REGISTRY_KEY, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
	if err != nil {
		return fmt.Errorf("failed to restrict the settings key %s: %w", path, err)
	}

	if port == "" {
		stored, _, err := key.GetStringValue(portName)
		if err != nil && !errors.Is(err, registry.ErrNotExist) {
			return fmt.Errorf("failed to read %s from the settings key %s: %w", portName, path, err)
		}
		port = stored
	}
	if port == "" {
		port = defaultPort
	}
	return key.SetStringValue(portName, port)
}
