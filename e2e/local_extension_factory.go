// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2025 Steadybit GmbH

package e2e

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
)

type LocalExtensionFactory struct {
	Name       string
	Port       int
	Executable string
	Command    *exec.Cmd
	ExtraArgs  func() []string
	ExtraEnv   func() map[string]string
}

func (f *LocalExtensionFactory) Create(ctx context.Context, e Environment) error {
	start := time.Now()
	// The build under test is instrumented, so the e2e run can collect coverage; release builds are not.
	if err := os.Setenv("BUILD_WITH_COVERAGE", "true"); err != nil {
		return err
	}
	out, err := e.ExecuteProcess(ctx, "make", "artifact")
	printOutput(out)
	if err != nil {
		return err
	}

	artifact, err := findExtensionArtifact(distPath)
	if err != nil {
		return err
	}
	log.Info().
		TimeDiff("duration", time.Now(), start).
		Str("artifact", artifact).
		Msg("extension created")

	artifactDir, err := extractArtifact(artifact)
	if err != nil {
		return err
	}
	log.Info().
		TimeDiff("duration", time.Now(), start).
		Str("artifactDir", artifactDir).
		Msg("extension extracted")

	artifactExecutable, err := findExtensionExecutable(artifactDir)
	if err != nil {
		return err
	}
	log.Info().
		TimeDiff("duration", time.Now(), start).
		Str("artifactExecutable", artifactExecutable).
		Msg("extension executable found")
	f.Executable = artifactExecutable

	// The stress and fill attacks run these tools, which the installer ships next to the extension.
	out, err = e.ExecuteProcess(ctx, "powershell", "-ExecutionPolicy", "Bypass", "-File", "scripts/build-attack-tools.ps1", "-OutDir", artifactDir)
	printOutput(out)
	if err != nil {
		return fmt.Errorf("failed to build the attack tools: %w", err)
	}

	return nil
}

func printOutput(out string) {
	for line := range strings.SplitSeq(out, "\n") {
		if line != "" {
			fmt.Println("🏠", line)
		}
	}
}

func (f *LocalExtensionFactory) Start(ctx context.Context, _ Environment) (Extension, error) {
	err := f.startAndAwait(ctx)
	if err != nil {
		return nil, err
	}
	ext := NewLocalExtension(fmt.Sprintf("http://127.0.0.1:%d", f.Port))
	return ext, nil
}

func (f *LocalExtensionFactory) Stop(_ context.Context, _ Environment, _ Extension) error {
	if f.Command != nil {
		err := f.Command.Process.Kill()
		if err != nil {
			log.Error().Err(err).Msg("failed to kill")
		}
	}
	return nil
}

func (f *LocalExtensionFactory) startAndAwait(ctx context.Context) error {
	log.Info().Msg("starting extension")
	var args []string
	if f.ExtraArgs != nil {
		args = f.ExtraArgs()
	}
	cmd := exec.CommandContext(ctx, f.Executable, args...)
	cmd.Stdout = &PrefixWriter{prefix: []byte("🧊 "), w: os.Stdout}
	cmd.Stderr = &PrefixWriter{prefix: []byte("🧊 "), w: os.Stderr}

	currentEnv := os.Environ()
	customEnv := append(currentEnv, fmt.Sprintf("STEADYBIT_EXTENSION_PORT=%d", f.Port))
	for k, v := range f.ExtraEnv() {
		customEnv = append(customEnv, fmt.Sprintf("%s=%s", k, v))
	}
	var pathEnv string
	for _, envVar := range customEnv {
		if strings.HasPrefix(envVar, "PATH=") {
			pathEnv = envVar
		}
	}
	if pathEnv == "" {
		pathEnv = "PATH=" + filepath.Dir(f.Executable)
	} else {
		pathEnv = pathEnv + ";" + filepath.Dir(f.Executable)
	}

	log.Info().Str("path", pathEnv).Msg("Setting custom path environment")
	cmd.Env = append(customEnv, pathEnv)

	err := awaitStartup(cmd, awaitLog("Starting extension http server on "))
	if err != nil {
		return err
	}
	log.Info().Strs("cmd", cmd.Args).Msg("started extension")
	f.Command = cmd
	return nil
}
