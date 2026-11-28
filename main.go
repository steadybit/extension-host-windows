// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2025 Steadybit GmbH
//go:build windows

package main

import (
	"context"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/steadybit/action-kit/go/action_kit_api/v2"
	"github.com/steadybit/action-kit/go/action_kit_sdk"
	"github.com/steadybit/discovery-kit/go/discovery_kit_api"
	"github.com/steadybit/discovery-kit/go/discovery_kit_sdk"
	"github.com/steadybit/extension-host-windows/config"
	"github.com/steadybit/extension-host-windows/exthostwindows"
	"github.com/steadybit/extension-host-windows/exthostwindows/utils"
	"github.com/steadybit/extension-kit/extbuild"
	"github.com/steadybit/extension-kit/exthealth"
	"github.com/steadybit/extension-kit/exthttp"
	"github.com/steadybit/extension-kit/extlogging"
	"github.com/steadybit/extension-kit/extotel"
	"github.com/steadybit/extension-kit/extruntime"
	"github.com/steadybit/extension-kit/extsignals"
)

func main() {
	extlogging.InitZeroLog()

	// Export OpenTelemetry traces when an OTLP endpoint is configured, so an
	// operator debugging a slow or timing-out action can see what happened inside
	// this extension. Off, and free, until OTEL_EXPORTER_OTLP_ENDPOINT is set —
	// see the extension-kit README for the full set of variables.
	shutdownTracing := extotel.InitOpenTelemetry()

	// Register a QoS policy cleanup routine as additional safeguard.
	stopQosCleanup := exthostwindows.RegisterQosPolicyCleanup()
	extensionRegistry := exthostwindows.NewExtensionRegistry("Extension Host Windows", 0, []string{"ACTION", "DISCOVERY"})

	// Register Windows Service early during startup to log messages as Windows application events
	isService := exthostwindows.ActivateWindowsServiceHandler(func() {
		action_kit_sdk.StopAllActiveActions("Windows service stopped")
		err := extensionRegistry.RemoveLocalDiscovery()
		if err != nil {
			log.Error().Err(err).Msg("unable to remove local discovery from the Windows registry")
		}
		stopQosCleanup()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdownTracing(ctx); err != nil {
			log.Warn().Err(err).Msg("OpenTelemetry shutdown failed")
		}
	})

	// Attacks are stopped through their job objects only, so without it their processes would outlive the extension.
	// Set up once the service handler runs, so a failure stops the service instead of looking like a crash, which the
	// service manager would answer with a restart.
	if err := utils.KillChildProcessesOnExit(); err != nil {
		log.Fatal().Err(err).Msg("failed to set up the job object for the attack processes")
	}
	// Once the service handler runs, so its log lines reach the event log. In the background, as reverting a time travel
	// may wait for the time service and a resync; a new time travel is rejected while the old one is still applied.
	go exthostwindows.RevertLeftovers()

	extbuild.PrintBuildInformation()
	extruntime.LogRuntimeInformation(zerolog.InfoLevel)
	go exthostwindows.LogTestSigningStatus()

	config.ParseConfiguration()
	config.ValidateConfiguration()

	extensionRegistry.Port(config.Config.Port) // update port once configuration is parsed

	// The agent runs on the same host and reaches the extension via localhost (see the extension
	// registry), so keep the unauthenticated API off the network. STEADYBIT_EXTENSION_BIND_ADDRESS
	// overrides this for an agent on another host.
	exthttp.SetDefaultBindAddress(exthttp.BindAddressLocalhost)

	exthealth.SetReady(false)
	exthealth.StartProbes(int(config.Config.HealthPort))

	action_kit_sdk.RegisterAction(exthostwindows.NewShutdownAction())
	action_kit_sdk.RegisterAction(exthostwindows.NewStopProcessAction())
	action_kit_sdk.RegisterAction(exthostwindows.NewNetworkBlockDnsContainerAction())
	action_kit_sdk.RegisterAction(exthostwindows.NewNetworkBlackholeContainerAction())
	action_kit_sdk.RegisterAction(exthostwindows.NewNetworkLimitBandwidthContainerAction())
	action_kit_sdk.RegisterAction(exthostwindows.NewNetworkDelayContainerAction())
	action_kit_sdk.RegisterAction(exthostwindows.NewNetworkCorruptPackagesContainerAction())
	action_kit_sdk.RegisterAction(exthostwindows.NewNetworkPackageLossContainerAction())
	action_kit_sdk.RegisterAction(exthostwindows.NewTimetravelAction())
	action_kit_sdk.RegisterAction(exthostwindows.NewStressCpuAction())
	action_kit_sdk.RegisterAction(exthostwindows.NewStressIoAction())
	action_kit_sdk.RegisterAction(exthostwindows.NewFillMemAction())
	action_kit_sdk.RegisterAction(exthostwindows.NewFillDiskAction())

	discovery_kit_sdk.Register(exthostwindows.NewHostDiscovery())

	exthttp.RegisterRevisionedHandler("/", getExtensionList)

	if !isService {
		// A service is stopped by the SCM, and the stop handler above does what the
		// signal handlers would; their exit on SIGTERM would preempt the SCM.
		extsignals.ActivateSignalHandlers()
	}

	action_kit_sdk.RegisterCoverageEndpoints()

	err := extensionRegistry.SetupLocalDiscovery()
	if err != nil {
		log.Error().Err(err).Msg("unable to setup local discovery in the Windows registry, automatic local discovery is disabled")
	}

	exthealth.SetReady(true)

	exthttp.Listen(exthttp.ListenOpts{
		Port: int(config.Config.Port),
	})
}

type ExtensionListResponse struct {
	action_kit_api.ActionList       `json:",inline"`
	discovery_kit_api.DiscoveryList `json:",inline"`
}

func getExtensionList() ExtensionListResponse {
	return ExtensionListResponse{
		ActionList:    action_kit_sdk.GetActionList(),
		DiscoveryList: discovery_kit_sdk.GetDiscoveryList(),
	}
}
