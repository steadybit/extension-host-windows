// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2025 Steadybit GmbH

package exthostwindows

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/steadybit/extension-host-windows/exthostwindows/network"
	"github.com/steadybit/extension-host-windows/exthostwindows/utils"

	"github.com/steadybit/action-kit/go/action_kit_api/v2"
	akn "github.com/steadybit/action-kit/go/action_kit_commons/network"
	"github.com/steadybit/action-kit/go/action_kit_sdk"
	"github.com/steadybit/extension-host-windows/config"
	extensionKit "github.com/steadybit/extension-kit"
	"github.com/steadybit/extension-kit/extutil"
)

type networkOptsProvider func(ctx context.Context, request action_kit_api.PrepareActionRequestBody) (network.WinOpts, action_kit_api.Messages, error)

type networkOptsDecoder func(data json.RawMessage) (network.WinOpts, error)

type networkAction struct {
	description  action_kit_api.ActionDescription
	optsProvider networkOptsProvider
	optsDecoder  networkOptsDecoder
}

type NetworkActionState struct {
	NetworkOpts json.RawMessage
	Execution   network.Execution
}

// Make sure networkAction implements all required interfaces
var _ action_kit_sdk.Action[NetworkActionState] = (*networkAction)(nil)
var _ action_kit_sdk.ActionWithStop[NetworkActionState] = (*networkAction)(nil)

var durationParamter = action_kit_api.ActionParameter{
	Name:         "duration",
	Label:        "Duration",
	Description:  new("How long should the network be affected?"),
	Type:         action_kit_api.ActionParameterTypeDuration,
	DefaultValue: new("30s"),
	Required:     new(true),
	Order:        new(0),
}

var networkInterfaceParameter = action_kit_api.ActionParameter{
	Name:  "networkInterface",
	Label: "Network Interface",
	// Kept short for the tooltip, the README has the details.
	Description: new("Interface names as Windows shows them, e.g. Ethernet 2 or vEthernet (WSL), without quotes. " +
		"See the host.nic attribute of the target, or run Get-NetAdapter on the host. All interfaces if none specified."),
	Type:     action_kit_api.ActionParameterTypeStringArray,
	Required: new(false),
	Options: new([]action_kit_api.ParameterOption{
		action_kit_api.ParameterOptionsFromTargetAttribute{Attribute: hostNicAttribute},
	}),
	Group: new(groupTrafficFilter),
	Order: new(107),
}

var commonNetworkParameters = []action_kit_api.ActionParameter{
	durationParamter,
	{
		Name:         "hostname",
		Label:        "Include Hostnames",
		Description:  new("Restrict to/from which hosts the traffic is affected."),
		Type:         action_kit_api.ActionParameterTypeStringArray,
		DefaultValue: new(""),
		Advanced:     new(true),
		Group:        new(groupTrafficFilter),
		Order:        new(101),
	},
	{
		Name:         "ip",
		Label:        "Include IPs/CIDRs",
		Description:  new("Restrict to/from which IP addresses or blocks the traffic is affected."),
		Type:         action_kit_api.ActionParameterTypeStringArray,
		DefaultValue: new(""),
		Advanced:     new(true),
		Group:        new(groupTrafficFilter),
		Order:        new(102),
	},
	{
		Name:         "port",
		Label:        "Include Ports",
		Description:  new("Restrict to/from which ports the traffic is affected."),
		Type:         action_kit_api.ActionParameterTypeStringArray,
		DefaultValue: new(""),
		Advanced:     new(true),
		Group:        new(groupTrafficFilter),
		Order:        new(103),
	},
	{
		Name:        "excludeHostname",
		Label:       "Exclude Hostnames",
		Description: new("Exclude traffic to/from these hosts from being affected. Excludes always take precedence over the include restrictions above (hostnames, IPs/CIDRs, ports)."),
		Type:        action_kit_api.ActionParameterTypeStringArray,
		Required:    new(false),
		Advanced:    new(true),
		Group:       new(groupTrafficFilter),
		Order:       new(104),
	},
	{
		Name:        "excludeIp",
		Label:       "Exclude IPs/CIDRs",
		Description: new("Exclude traffic to/from these IP addresses or CIDR blocks from being affected. Excludes always take precedence over the include restrictions above (hostnames, IPs/CIDRs, ports), e.g. affect all traffic except 10.0.0.0/8."),
		Type:        action_kit_api.ActionParameterTypeStringArray,
		Required:    new(false),
		Advanced:    new(true),
		Group:       new(groupTrafficFilter),
		Order:       new(105),
	},
	{
		Name:        "excludePort",
		Label:       "Exclude Ports",
		Description: new("Exclude traffic to/from these ports or port ranges (e.g. 3389 or 8000-8100) on any address. Excludes always take precedence over the include restrictions above. Prefer port ranges over long lists of single ports: every entry adds network rules, and too many make the attack fail. Ranges within 49152-65535 also spare outgoing connections whose local port falls into them."),
		Type:        action_kit_api.ActionParameterTypeStringArray,
		Required:    new(false),
		Advanced:    new(true),
		Group:       new(groupTrafficFilter),
		Order:       new(106),
	},
}

func (a *networkAction) NewEmptyState() NetworkActionState {
	return NetworkActionState{}
}

func (a *networkAction) Describe() action_kit_api.ActionDescription {
	return a.description
}

func (a *networkAction) Prepare(ctx context.Context, state *NetworkActionState, request action_kit_api.PrepareActionRequestBody) (*action_kit_api.PrepareResult, error) {
	_, err := CheckTargetHostname(request.Target.Attributes)
	if err != nil {
		return nil, err
	}

	opts, messages, err := a.optsProvider(ctx, request)
	if err != nil {
		return nil, extensionKit.WrapError(err)
	}

	if messages == nil {
		messages = []action_kit_api.Message{} // prevent empty messages response
	}

	rawOpts, err := json.Marshal(opts)
	if err != nil {
		return nil, extensionKit.ToError("Failed to serialize network settings.", err)
	}

	state.NetworkOpts = rawOpts
	state.Execution = network.Execution{Id: request.ExecutionId}
	if ec := request.ExecutionContext; ec != nil {
		if ec.ExperimentKey != nil {
			state.Execution.ExperimentKey = *ec.ExperimentKey
		}
		if ec.ExecutionId != nil {
			state.Execution.ExperimentExecutionId = *ec.ExecutionId
		}
	}

	return &action_kit_api.PrepareResult{Messages: &messages}, nil
}

func (a *networkAction) Start(ctx context.Context, state *NetworkActionState) (*action_kit_api.StartResult, error) {
	start := time.Now()
	defer func() { log.Debug().Dur("total", time.Since(start)).Msg("network action started") }()

	opts, err := a.optsDecoder(state.NetworkOpts)
	if err != nil {
		return nil, extensionKit.ToError("Failed to deserialize network settings.", err)
	}

	result := action_kit_api.StartResult{Messages: &action_kit_api.Messages{
		{
			Level:   extutil.Ptr(action_kit_api.Info),
			Message: opts.String(),
		},
	}}

	err = network.Apply(ctx, state.Execution, opts)
	if err != nil {
		return &result, extensionKit.ToError("Failed to apply network settings.", err)
	}

	return &result, nil
}

func (a *networkAction) Stop(ctx context.Context, state *NetworkActionState) (*action_kit_api.StopResult, error) {
	start := time.Now()
	defer func() { log.Debug().Dur("total", time.Since(start)).Msg("network action stopped") }()

	opts, err := a.optsDecoder(state.NetworkOpts)
	if err != nil {
		return nil, extensionKit.ToError("Failed to deserialize network settings.", err)
	}

	if err := network.Revert(ctx, state.Execution, opts); err != nil {
		return nil, extensionKit.ToError("Failed to revert network settings.", err)
	}

	return nil, nil
}

// parseExcludePorts parses the Exclude Ports parameter. Overlapping and adjacent ranges are merged, which keeps the
// WinDivert filter short, and ports adding up to every port are rejected, as the attack would spare all tcp and udp
// traffic.
func parseExcludePorts(raw []string) ([]akn.PortRange, error) {
	var ranges []akn.PortRange
	for _, r := range raw {
		// Only the whitespace around the entry and around the "-" is dropped: removing all of it would glue two ports
		// entered in one field, e.g. "22 80", into another port.
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if from, to, ok := strings.Cut(r, "-"); ok {
			r = strings.TrimSpace(from) + "-" + strings.TrimSpace(to)
		}
		parsed, err := akn.ParsePortRange(r)
		if err != nil {
			return nil, fmt.Errorf("invalid exclude port: %w", err)
		}
		ranges = append(ranges, parsed)
	}

	ranges = mergePortRanges(ranges)
	for _, r := range ranges {
		if r.From <= akn.PortRangeAny.From && r.To >= akn.PortRangeAny.To {
			return nil, errors.New("excluding all ports would spare all tcp and udp traffic from the attack, exclude specific ports or port ranges instead")
		}
	}
	return ranges, nil
}

// mergePortRanges sorts the ranges and merges the overlapping and adjacent ones.
func mergePortRanges(ranges []akn.PortRange) []akn.PortRange {
	ranges = slices.Clone(ranges)
	slices.SortFunc(ranges, func(a, b akn.PortRange) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
	})
	var merged []akn.PortRange
	for _, r := range ranges {
		if n := len(merged); n > 0 && (merged[n-1].Overlap(r) || merged[n-1].IsNeighbor(r)) {
			merged[n-1] = merged[n-1].Merge(r)
			continue
		}
		merged = append(merged, r)
	}
	return merged
}

func mapToNetworkFilter(ctx context.Context, actionConfig map[string]any, restrictedEndpoints []action_kit_api.RestrictedEndpoint) (network.Filter, action_kit_api.Messages, error) {
	ipsAndHosts := append(
		extutil.ToStringArray(actionConfig["ip"]),
		extutil.ToStringArray(actionConfig["hostname"])...,
	)
	includeCidrs, err := utils.MapToNetworks(ctx, ipsAndHosts...)
	if err != nil {
		return network.Filter{}, nil, err
	}

	//if no hostname/ip specified we affect all ips
	if len(includeCidrs) == 0 {
		includeCidrs = akn.NetAny
	}

	portRanges, err := utils.ParsePortRanges(extutil.ToStringArray(actionConfig["port"]))
	if err != nil {
		return network.Filter{}, nil, err
	}
	if len(portRanges) == 0 {
		//if no hostname/ip specified we affect all ports
		portRanges = []akn.PortRange{akn.PortRangeAny}
	}

	includes := akn.NewNetWithPortRanges(includeCidrs, portRanges...)
	for i := range includes {
		includes[i].Comment = "parameters"
	}

	excludes, err := toExcludes(restrictedEndpoints)
	if err != nil {
		return network.Filter{}, nil, err
	}

	excludeCidrs, err := utils.MapToNetworks(ctx, append(
		extutil.ToStringArray(actionConfig["excludeIp"]),
		extutil.ToStringArray(actionConfig["excludeHostname"])...,
	)...)
	if err != nil {
		return network.Filter{}, nil, err
	}
	userExcludes := akn.NewNetWithPortRanges(excludeCidrs, akn.PortRangeAny)
	for i := range userExcludes {
		userExcludes[i].Comment = "parameters"
	}
	excludes = append(excludes, userExcludes...)

	excludePorts, err := parseExcludePorts(extutil.ToStringArray(actionConfig["excludePort"]))
	if err != nil {
		return network.Filter{}, nil, err
	}

	excludes = append(excludes, akn.ComputeExcludesForOwnIpAndPorts(config.Config.Port, config.Config.HealthPort)...)

	messages := []action_kit_api.Message{} // make sure messages is not nil
	excludes, condensed := condenseExcludes(excludes)
	if condensed {
		messages = append(messages, action_kit_api.Message{
			Level: extutil.Ptr(action_kit_api.Warn),
			Message: "Some excludes (to protect agent and extensions) were aggregated to reduce the number of commands necessary." +
				"This may lead to less specific exclude rules, some traffic might not be affected, as expected. " +
				"You can avoid this by configuring a more specific attack (e.g. by specifying ports or CIDRs).",
		})
	}

	interfaces, err := networkInterfaces(extutil.ToStringArray(actionConfig["networkInterface"]))
	if err != nil {
		return network.Filter{}, nil, err
	}

	return network.Filter{
		Include:      includes,
		Exclude:      excludes,
		ExcludePorts: excludePorts,
		Interfaces:   interfaces,
	}, messages, nil
}

func condenseExcludes(excludes []akn.NetWithPortRange) ([]akn.NetWithPortRange, bool) {
	l := len(excludes)
	excludes = utils.CondenseNetWithPortRange(excludes, 500)
	return excludes, l != len(excludes)
}

func toExcludes(restrictedEndpoints []action_kit_api.RestrictedEndpoint) ([]akn.NetWithPortRange, error) {
	var excludes []akn.NetWithPortRange

	for _, restrictedEndpoint := range restrictedEndpoints {
		_, cidr, err := net.ParseCIDR(restrictedEndpoint.Cidr)
		if err != nil {
			return nil, fmt.Errorf("invalid cidr %s: %w", restrictedEndpoint.Cidr, err)
		}

		portRange := akn.PortRangeAny
		if restrictedEndpoint.PortMin != 0 || restrictedEndpoint.PortMax != 0 {
			portRange = akn.PortRange{From: uint16(restrictedEndpoint.PortMin), To: uint16(restrictedEndpoint.PortMax)}
		}

		nwps := akn.NewNetWithPortRanges([]net.IPNet{*cidr}, portRange)
		for i := range nwps {
			var sb strings.Builder
			if restrictedEndpoint.Name != "" {
				sb.WriteString(restrictedEndpoint.Name)
				sb.WriteString(" ")
			}
			if restrictedEndpoint.Url != "" {
				sb.WriteString(restrictedEndpoint.Url)
			}
			nwps[i].Comment = strings.TrimSpace(sb.String())
		}

		excludes = append(excludes, nwps...)
	}
	return excludes, nil
}

// LogTestSigningStatus records whether test signing is enabled, which helps to diagnose WinDivert driver load failures.
func LogTestSigningStatus() {
	if isTestSigningEnabled, err := utils.IsTestSigningEnabled(); err != nil {
		log.Warn().Err(err).Msg("failed retrieving testsigning flag from the bcdedit.")
	} else {
		log.Info().Bool("testsigning", isTestSigningEnabled).Msg("checked testsigning flag of the machine")
	}
}

// networkInterfaces fails on names that do not exist on this host: without a matching interface the filter
// would not restrict the interfaces at all, and the attack would hit every interface.
func networkInterfaces(names []string) ([]network.Interface, error) {
	if len(names) == 0 {
		return nil, nil
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("failed to list network interfaces: %w", err)
	}
	return resolveInterfaces(names, ifaces)
}

// resolveInterfaces maps interface names to the interfaces of this host. Windows interface names (aliases) commonly
// contain spaces and parentheses, e.g. "Ethernet 2" or "vEthernet (WSL)"; they are matched as a whole. Like Windows
// itself, the match ignores case, and surrounding whitespace is dropped. Only an empty entry is skipped, as the platform
// sends it for an unset parameter; a blank one is a mistake, and skipping it would attack every interface.
func resolveInterfaces(names []string, ifaces []net.Interface) ([]network.Interface, error) {
	var interfaces []network.Interface
	var missing []string
	for _, name := range names {
		if name == "" {
			continue
		}
		trimmed := strings.TrimSpace(name)
		i := slices.IndexFunc(ifaces, func(iface net.Interface) bool {
			return strings.EqualFold(iface.Name, trimmed)
		})
		if i < 0 {
			missing = append(missing, strconv.Quote(name))
			continue
		}
		// Keep the name as Windows spells it, for the attack summary.
		found := network.Interface{Index: ifaces[i].Index, Name: ifaces[i].Name}
		if !slices.Contains(interfaces, found) {
			interfaces = append(interfaces, found)
		}
	}
	if len(missing) > 0 {
		available := make([]string, 0, len(ifaces))
		for _, iface := range ifaces {
			available = append(available, strconv.Quote(iface.Name))
		}
		return nil, fmt.Errorf("network interface %s not found, available: %s", strings.Join(missing, ", "), strings.Join(available, ", "))
	}
	return interfaces, nil
}
