// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package utils

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCreateDeleteOnCloseFile_DeletedOnClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fill")
	file, err := CreateDeleteOnCloseFile(path)
	require.NoError(t, err)
	require.NoError(t, file.Truncate(10<<20))

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, int64(10<<20), info.Size())

	_, err = CreateDeleteOnCloseFile(path)
	require.Error(t, err, "an existing file must not be reused")

	require.NoError(t, file.Close())
	_, err = os.Stat(path)
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestCreateDeleteOnCloseFile_KeptByChildUntilItEnds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fill")
	file, err := CreateDeleteOnCloseFile(path)
	require.NoError(t, err)

	child := exec.Command("ping", "-n", "30", "127.0.0.1")
	child.Stdout = file
	require.NoError(t, child.Start())
	t.Cleanup(func() { _ = child.Process.Kill() })
	require.NoError(t, file.Close())

	_, err = os.Stat(path)
	require.NoError(t, err, "the child still holds the file")

	require.NoError(t, child.Process.Kill())
	_ = child.Wait()
	_, err = os.Stat(path)
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestCreateDeleteOnCloseFile_DeletedWhenHolderIsKilled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fill")
	holder := helperCommand("hold-file")
	holder.Env = append(holder.Env, "HOLD_FILE_PATH="+path)
	stdout, err := holder.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, holder.Start())
	t.Cleanup(func() { _ = holder.Process.Kill() })

	line, err := bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "holding\n", line)
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, int64(10<<20), info.Size())

	require.NoError(t, holder.Process.Kill())
	_ = holder.Wait()
	_, err = os.Stat(path)
	assert.ErrorIs(t, err, os.ErrNotExist)
}
