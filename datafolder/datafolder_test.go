// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package datafolder

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

func isProtected(t *testing.T, path string) bool {
	t.Helper()
	e, err := open(path, windows.READ_CONTROL)
	require.NoError(t, err)
	defer e.close()
	return e.isDACLProtected()
}

func Test_Prepare_creates_a_protected_folder(t *testing.T) {
	dataFolder := filepath.Join(t.TempDir(), "data")

	require.NoError(t, Prepare(dataFolder, io.Discard))

	assert.True(t, isProtected(t, dataFolder))
	require.NoError(t, Prepare(dataFolder, io.Discard), "a second installation accepts the folder")
}

func Test_Prepare_protects_an_existing_folder_and_moves_what_users_could_change(t *testing.T) {
	dataFolder := filepath.Join(t.TempDir(), "data")
	require.NoError(t, os.Mkdir(dataFolder, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dataFolder, LogFileName), []byte("log"), 0644))
	// Inherits its access control list, so users may have added to it.
	require.NoError(t, os.Mkdir(filepath.Join(dataFolder, "folder"), 0755))
	target := filepath.Join(t.TempDir(), "target")
	require.NoError(t, os.WriteFile(target, []byte("target"), 0644))
	require.NoError(t, os.Link(target, filepath.Join(dataFolder, "hardlink")))

	require.NoError(t, Prepare(dataFolder, io.Discard))

	assert.True(t, isProtected(t, dataFolder))
	assert.FileExists(t, filepath.Join(dataFolder, LogFileName))
	assert.True(t, isProtected(t, filepath.Join(dataFolder, LogFileName)), "the kept file no longer inherits read access for users")
	assert.NoDirExists(t, filepath.Join(dataFolder, "folder"))
	assert.NoFileExists(t, filepath.Join(dataFolder, "hardlink"))
	quarantines, err := filepath.Glob(filepath.Join(dataFolder, "pre-lockdown-*"))
	require.NoError(t, err)
	require.Len(t, quarantines, 1)
	assert.DirExists(t, filepath.Join(quarantines[0], "folder"))
	assert.FileExists(t, filepath.Join(quarantines[0], "hardlink"))
	assert.FileExists(t, target)

	require.NoError(t, Prepare(dataFolder, io.Discard))
	again, err := filepath.Glob(filepath.Join(dataFolder, "pre-lockdown-*"))
	require.NoError(t, err)
	assert.Equal(t, quarantines, again, "the folder from the first run is kept")
}

func Test_Prepare_rejects_a_link(t *testing.T) {
	target := t.TempDir()
	dataFolder := filepath.Join(t.TempDir(), "data")
	if err := os.Symlink(target, dataFolder); err != nil {
		t.Skipf("cannot create a symbolic link: %v", err)
	}

	assert.ErrorContains(t, Prepare(dataFolder, io.Discard), "is a link")
}
