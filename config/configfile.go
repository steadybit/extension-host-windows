// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package config

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// DataDirectory is named after the installer's Manufacturer and ProductName, next to the agent's "Steadybit Agent"
// folder.
var DataDirectory = filepath.Join(os.Getenv("ProgramData"), "Steadybit GmbH", "Steadybit Windows Host Extension")

var ConfigFile = filepath.Join(DataDirectory, "config.env")

type Setting struct {
	Name  string
	Value string
}

// ParseConfigFile reads the format of the agent's config.env and of the EnvironmentFile of the Linux packages: one
// NAME=VALUE per line, optionally quoted. Other lines, such as # comments, are ignored.
func ParseConfigFile(content string) []Setting {
	var settings []Setting
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line = strings.TrimLeftFunc(line, unicode.IsSpace)
		if line == "" || line[0] == '#' {
			continue
		}
		name, value, found := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		if !found || name == "" {
			continue
		}
		settings = append(settings, Setting{Name: name, Value: unquote(strings.TrimSpace(value))})
	}
	return settings
}

func unquote(value string) string {
	if len(value) >= 2 && value[0] == value[len(value)-1] && (value[0] == '"' || value[0] == '\'') {
		return value[1 : len(value)-1]
	}
	return value
}
