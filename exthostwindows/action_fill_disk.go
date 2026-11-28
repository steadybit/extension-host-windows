// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package exthostwindows

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/steadybit/action-kit/go/action_kit_api/v2"
	"github.com/steadybit/action-kit/go/action_kit_sdk"
	"github.com/steadybit/extension-host-windows/exthostwindows/utils"
	"github.com/steadybit/extension-kit/extbuild"
	"github.com/steadybit/extension-kit/extutil"
)

type FillMode string
type FillMethod string

const (
	Percentage FillMode   = "PERCENTAGE"
	MBToFill   FillMode   = "MB_TO_FILL"
	MBLeft     FillMode   = "MB_LEFT"
	AtOnce     FillMethod = "AT_ONCE"
	OverTime   FillMethod = "OVER_TIME"
)

var FillDiskModes = struct {
	Percentage FillMode
	MBToFill   FillMode
	MBLeft     FillMode
}{
	Percentage: Percentage,
	MBToFill:   MBToFill,
	MBLeft:     MBLeft,
}

var FillDiskMethods = struct {
	AtOnce   FillMethod
	OverTime FillMethod
}{
	AtOnce:   AtOnce,
	OverTime: OverTime,
}

func (fm FillMode) IsValid() bool {
	switch fm {
	case FillDiskModes.MBLeft, FillDiskModes.Percentage, FillDiskModes.MBToFill:
		return true
	default:
		return false
	}
}

func (fm FillMethod) IsValid() bool {
	switch fm {
	case FillDiskMethods.AtOnce, FillDiskMethods.OverTime:
		return true
	default:
		return false
	}
}

type fillDiskAction struct {
	description  action_kit_api.ActionDescription
	optsProvider fillDiskOptsProvider
	// fillFiles holds the open fill file of each running attack by execution id. It is created to be deleted when its
	// last handle closes, so it is removed when the attack stops, and also when the extension dies.
	fillFiles sync.Map
}

type FillDiskOpts struct {
	Duration  time.Duration
	FillMode  FillMode
	Method    FillMethod
	Path      string
	ByteSize  uint64
	BlockSize uint
	FilePath  string
}

func BytesToMegabytes(bytes uint64) uint64 {
	return bytes / 1000 / 1000
}

// DdArgs are the arguments of coreutils for the method OverTime. dd writes to its stdout, which is the fill file.
func (o *FillDiskOpts) DdArgs() []string {
	allocationInMB := BytesToMegabytes(o.ByteSize)

	if uint64(o.BlockSize) > allocationInMB {
		o.BlockSize = max(uint(allocationInMB), 1)
	}

	numberOfBlocks := o.ByteSize / uint64(o.BlockSize)

	return []string{"dd", "iflag=fullblock", fmt.Sprintf("bs=%dM", o.BlockSize), fmt.Sprintf("count=%d", BytesToMegabytes(numberOfBlocks))}
}

type FillDiskActionState struct {
	StressOpts  FillDiskOpts
	ExecutionId uuid.UUID
}

var (
	_ action_kit_sdk.Action[FillDiskActionState]         = (*fillDiskAction)(nil)
	_ action_kit_sdk.ActionWithStop[FillDiskActionState] = (*fillDiskAction)(nil) // Optional, needed when the action needs a stop method
)

type fillDiskOptsProvider func(request action_kit_api.PrepareActionRequestBody) (*FillDiskOpts, error)

func NewFillDiskAction() action_kit_sdk.Action[FillDiskActionState] {
	return &fillDiskAction{
		description:  getFillDiskDescription(),
		optsProvider: fillDisk(),
	}
}

func (a *fillDiskAction) NewEmptyState() FillDiskActionState {
	return FillDiskActionState{}
}

func fillDisk() fillDiskOptsProvider {
	return func(request action_kit_api.PrepareActionRequestBody) (*FillDiskOpts, error) {
		duration := time.Duration(extutil.ToInt64(request.Config["duration"])) * time.Millisecond

		if duration < 1*time.Second {
			return nil, errors.New("duration must be greater / equal than 1s")
		}

		mode := FillMode(extutil.ToString(request.Config["mode"]))

		if !mode.IsValid() {
			return nil, fmt.Errorf("mode must be one of the following: %s, %s, %s", FillDiskModes.MBToFill, FillDiskModes.MBLeft, FillDiskModes.Percentage)
		}

		method := FillMethod(extutil.ToString(request.Config["method"]))

		if !method.IsValid() {
			return nil, fmt.Errorf("unit must be one of the following: %s, %s", FillDiskMethods.AtOnce, FillDiskMethods.OverTime)
		}

		path := extutil.ToString(request.Config["path"])

		if len(path) == 0 {
			return nil, errors.New("path must not be empty")
		}

		splitPath := strings.Split(path, ":")

		if len(splitPath) != 2 || len(splitPath[0]) != 1 {
			return nil, fmt.Errorf("path must be absolute and start with a drive letter, given: %s", path)
		}

		driveLetter := splitPath[0]

		fileInfo, err := os.Stat(path)

		if err != nil {
			return nil, err
		}

		if !fileInfo.IsDir() {
			return nil, errors.New("path must be a directory")
		}

		size := extutil.ToUInt(request.Config["size"])

		amountToAllocate, err := calculateAllocation(mode, driveLetter, uint64(size))

		if err != nil {
			return nil, err
		}

		blockSize := extutil.ToUInt(request.Config["blocksize"])

		if blockSize <= 1 || blockSize > 1024 {
			return nil, fmt.Errorf("blocksize must be at least 1 and lesser or equal to 1024")
		}

		return &FillDiskOpts{
			Duration:  duration,
			ByteSize:  amountToAllocate,
			Method:    method,
			FillMode:  mode,
			Path:      path,
			BlockSize: blockSize,
			FilePath:  filepath.Join(path, fmt.Sprintf("steadybit-disk-fill-%s", uuid.NewString())),
		}, nil
	}
}

func calculateAllocation(fillMode FillMode, driveLetter string, percentageOrMegabytes uint64) (uint64, error) {
	availableSpace, totalSpace, err := utils.GetDriveSpace(driveLetter)

	if err != nil {
		return 0, err
	}

	if fillMode == MBLeft {
		wantToAllocate := percentageOrMegabytes * 1000 * 1000
		if availableSpace < wantToAllocate {
			return 0, fmt.Errorf("not enough space on the drive")
		}

		return availableSpace - wantToAllocate, nil
	}

	if fillMode == MBToFill {
		wantToAllocate := percentageOrMegabytes * 1000 * 1000
		if availableSpace < wantToAllocate {
			return 0, fmt.Errorf("not enough space on the drive")
		}

		return wantToAllocate, nil
	}

	if fillMode == Percentage {
		currentlyAllocated := ((float64(totalSpace) - float64(availableSpace)) / float64(totalSpace)) * 100

		if currentlyAllocated > float64(percentageOrMegabytes) {
			return 0, nil
		}

		totalModifier := (float64(percentageOrMegabytes) - currentlyAllocated) / 100

		wantToAllocate := float64(totalSpace) * totalModifier

		return uint64(wantToAllocate), nil
	}

	return 0, fmt.Errorf("unknown fill mode")
}

func getFillDiskDescription() action_kit_api.ActionDescription {
	return action_kit_api.ActionDescription{
		Id:          fmt.Sprintf("%s.fill_disk", BaseActionID),
		Label:       "Fill Disk",
		Description: "Fills the disk of the host for the given duration.",
		Version:     extbuild.GetSemverVersionStringOrUnknown(),
		Icon:        new(string(fillDiskIcon)),
		TargetSelection: new(action_kit_api.TargetSelection{
			TargetType:         targetID,
			SelectionTemplates: &targetSelectionTemplates,
		}),
		Technology: new(WindowsHostTechnology),
		Category:   new("Resource"),

		Kind: action_kit_api.Attack,

		TimeControl: action_kit_api.TimeControlExternal,

		Parameters: []action_kit_api.ActionParameter{
			{
				Name:         "duration",
				Label:        "Duration",
				Description:  new("How long should the disk be filled?"),
				Type:         action_kit_api.Duration,
				DefaultValue: new("30s"),
				Required:     new(true),
				Order:        new(1),
			},
			{
				Name:         "mode",
				Label:        "Mode",
				Description:  new("Decide how to specify the amount to fill the disk:\n\noverall percentage of filled disk space in percent,\n\nMegabytes to write,\n\nMegabytes to leave free on disk"),
				Required:     new(true),
				Order:        new(2),
				DefaultValue: new("PERCENTAGE"),
				Type:         action_kit_api.String,
				Options: new([]action_kit_api.ParameterOption{
					action_kit_api.ExplicitParameterOption{
						Label: "Overall percentage of filled disk space in percent",
						Value: string(Percentage),
					},
					action_kit_api.ExplicitParameterOption{
						Label: "Megabytes to write",
						Value: string(MBToFill),
					},
					action_kit_api.ExplicitParameterOption{
						Label: "Megabytes to leave free on disk",
						Value: string(MBLeft),
					},
				}),
			},
			{
				Name:         "size",
				Label:        "Fill Value (depending on Mode)",
				Description:  new("Depending on the mode, specify the percentage of filled disk space or the number of Megabytes to be written or left free."),
				Type:         action_kit_api.Integer,
				DefaultValue: new("80"),
				Required:     new(true),
				Order:        new(3),
			},
			{
				Name:         "path",
				Label:        "File Destination",
				Description:  new("Where to temporarily write the file for filling the disk. It will be cleaned up afterwards."),
				Type:         action_kit_api.String,
				DefaultValue: new("C:\\"),
				Required:     new(true),
				Order:        new(4),
			},
			{
				Name:         "method",
				Label:        "Method used to fill disk",
				Description:  new("Should the disk filled at once or over time?"),
				Required:     new(true),
				Order:        new(5),
				DefaultValue: new("AT_ONCE"),
				Type:         action_kit_api.String,
				Advanced:     new(true),
				Group:        new(groupFillBehavior),
				Options: new([]action_kit_api.ParameterOption{
					action_kit_api.ExplicitParameterOption{
						Label: "At once",
						Value: string(AtOnce),
					},
					action_kit_api.ExplicitParameterOption{
						Label: "Over time (dd)",
						Value: string(OverTime),
					},
				}),
			},
			{
				Name:         "blocksize",
				Label:        "Block Size (in MBytes) of the File to Write for method `OverTime`",
				Description:  new("Define the block size for writing the file with the dd command. If the block size is larger than the fill value, the fill value will be used as block size."),
				Type:         action_kit_api.Integer,
				DefaultValue: new("5"),
				Required:     new(true),
				Order:        new(6),
				MinValue:     new(1),
				MaxValue:     new(1024),
				Advanced:     new(true),
				Group:        new(groupFillBehavior),
			},
		},
		Stop: new(action_kit_api.MutatingEndpointReference{}),
	}
}

func (a *fillDiskAction) Describe() action_kit_api.ActionDescription {
	return a.description
}

func (a *fillDiskAction) Prepare(ctx context.Context, state *FillDiskActionState, request action_kit_api.PrepareActionRequestBody) (*action_kit_api.PrepareResult, error) {
	if _, err := CheckTargetHostname(request.Target.Attributes); err != nil {
		return nil, err
	}

	opts, err := a.optsProvider(request)
	if err != nil {
		return nil, err
	}
	state.StressOpts = *opts

	state.ExecutionId = request.ExecutionId
	return nil, nil
}

func (a *fillDiskAction) Start(ctx context.Context, state *FillDiskActionState) (*action_kit_api.StartResult, error) {
	opts := &state.StressOpts
	executable := resolveExecutable("coreutils", "STEADYBIT_COREUTILS")
	var ddArgs []string
	if opts.Method == OverTime {
		if err := utils.IsExecutableOperational(executable, "dd", "--help"); err != nil {
			return nil, err
		}
		if err := utils.IsExecutableOperational("devzero", "--help"); err != nil {
			return nil, err
		}
		ddArgs = opts.DdArgs()
	}

	file, err := utils.CreateDeleteOnCloseFile(opts.FilePath)
	if err != nil {
		return nil, fmt.Errorf("failed to start the disk fill attack: %w", err)
	}
	var message string
	if opts.Method == AtOnce {
		// Extending the file reserves its space on the drive without writing it, like fsutil file createNew.
		err = file.Truncate(int64(opts.ByteSize))
		message = fmt.Sprintf("Filled %d MB at once with %s.", BytesToMegabytes(opts.ByteSize), opts.FilePath)
	} else {
		ddCmd := exec.Command(executable, ddArgs...)
		devzeroCmd := exec.Command("devzero") //NOSONAR the installer adds the folder of devzero to PATH
		log.Info().Msgf("Running command: %s, %s.", ddCmd.Path, ddCmd.Args)
		err = startDevzeroIntoDd(state.ExecutionId, devzeroCmd, ddCmd, file)
		message = fmt.Sprintf("Filling %d MB over time with %s: %s.", BytesToMegabytes(opts.ByteSize), opts.FilePath, strings.Join(ddArgs, " "))
	}
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("failed to start the disk fill attack: %w", err)
	}
	a.fillFiles.Store(state.ExecutionId, file)

	return &action_kit_api.StartResult{Messages: infoMessage(message)}, nil
}

func (a *fillDiskAction) Stop(_ context.Context, state *FillDiskActionState) (*action_kit_api.StopResult, error) {
	// dd holds the fill file as well, the file is deleted once dd and the extension closed it.
	err := utils.StopAttackProcesses(state.ExecutionId, 0)
	file, ok := a.fillFiles.LoadAndDelete(state.ExecutionId)
	if ok {
		if closeErr := file.(*os.File).Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to remove the fill file: %w", closeErr))
		}
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	return &action_kit_api.StopResult{Messages: infoMessage("Removed the fill file.")}, nil
}

// startDevzeroIntoDd starts dd with the output of devzero as input and out as output, both in the job of the attack,
// and stops devzero once dd ended.
func startDevzeroIntoDd(executionId uuid.UUID, devzeroCmd, ddCmd *exec.Cmd, out *os.File) error {
	pipeReader, pipeWriter, err := os.Pipe()
	if err != nil {
		return err
	}
	// Each process holds its own end; the ends of the extension would keep the pipe open.
	defer func() {
		_ = pipeReader.Close()
		_ = pipeWriter.Close()
	}()
	devzeroCmd.Stdout = pipeWriter
	ddCmd.Stdin = pipeReader
	ddCmd.Stdout = out
	ddCmd.Stderr = os.Stderr

	if err := utils.StartAttackProcess(executionId, devzeroCmd); err != nil {
		return fmt.Errorf("failed to start devzero: %w", err)
	}
	go func() { _ = devzeroCmd.Wait() }()
	if err := utils.StartAttackProcess(executionId, ddCmd); err != nil {
		return fmt.Errorf("failed to start dd: %w", err)
	}
	go func() {
		if err := ddCmd.Wait(); err != nil {
			log.Err(err).Msg("dd failed executing: might have been stopped forcefully")
		}
		_ = devzeroCmd.Process.Kill()
	}()
	return nil
}
