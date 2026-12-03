// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package exthostwindows

import "github.com/steadybit/action-kit/go/action_kit_sdk"

// RegisterActions registers every action of the extension.
func RegisterActions() {
	action_kit_sdk.RegisterAction(NewShutdownAction())
	action_kit_sdk.RegisterAction(NewStopProcessAction())
	action_kit_sdk.RegisterAction(NewNetworkBlockDnsContainerAction())
	action_kit_sdk.RegisterAction(NewNetworkBlackholeContainerAction())
	action_kit_sdk.RegisterAction(NewNetworkLimitBandwidthContainerAction())
	action_kit_sdk.RegisterAction(NewNetworkDelayContainerAction())
	action_kit_sdk.RegisterAction(NewNetworkCorruptPackagesContainerAction())
	action_kit_sdk.RegisterAction(NewNetworkPackageLossContainerAction())
	action_kit_sdk.RegisterAction(NewTimetravelAction())
	action_kit_sdk.RegisterAction(NewStressCpuAction())
	action_kit_sdk.RegisterAction(NewStressIoAction())
	action_kit_sdk.RegisterAction(NewFillMemAction())
	action_kit_sdk.RegisterAction(NewFillDiskAction())
}
