// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseConfigFile(t *testing.T) {
	content := "# comment\r\n" +
		"\r\n" +
		"STEADYBIT_EXTENSION_PORT=8086 \r\n" +
		"  STEADYBIT_LOG_LEVEL = debug\r\n" +
		"QUOTED=\"a b\" \n" +
		"SINGLE='c'\n" +
		"EMPTY=\n" +
		"WITH_EQUALS=a=b\n" +
		"not an assignment\n" +
		"=no name\n" +
		"   # indented comment=1\n" +
		"STEADYBIT_EXTENSION_PORT=8087"

	assert.Equal(t, []Setting{
		{"STEADYBIT_EXTENSION_PORT", "8086"},
		{"STEADYBIT_LOG_LEVEL", "debug"},
		{"QUOTED", "a b"},
		{"SINGLE", "c"},
		{"EMPTY", ""},
		{"WITH_EQUALS", "a=b"},
		{"STEADYBIT_EXTENSION_PORT", "8087"},
	}, ParseConfigFile(content))
}

func TestParseConfigFile_onlyComments(t *testing.T) {
	assert.Empty(t, ParseConfigFile("# STEADYBIT_EXTENSION_PORT=8085\r\n"))
}
