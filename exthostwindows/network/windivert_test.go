// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2025 Steadybit GmbH

package network

import (
	"errors"
	"strings"
	"testing"

	akn "github.com/steadybit/action-kit/go/action_kit_commons/network"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWinDivertGetStartEndIP1(t *testing.T) {
	parsedNet, err := akn.ParseCIDR("1.1.1.1/24")
	require.NoError(t, err)

	startIp, endIp, err := getStartEndIP(*parsedNet)
	require.NoError(t, err)

	assert.Equal(t, "1.1.1.0", startIp.String())
	assert.Equal(t, "1.1.1.255", endIp.String())
}

func TestWinDivertGetStartEndIP2(t *testing.T) {
	parsedNet, err := akn.ParseCIDR("1.1.3.120/22")
	require.NoError(t, err)

	startIp, endIp, err := getStartEndIP(*parsedNet)
	require.NoError(t, err)

	assert.Equal(t, "1.1.0.0", startIp.String())
	assert.Equal(t, "1.1.3.255", endIp.String())
}

func TestWinDivertBuildFilterInclude(t *testing.T) {
	net1, err := akn.ParseCIDR("1.1.1.1/24")
	require.NoError(t, err)
	f := Filter{
		Direction: DirectionOutgoing,
		Include: []akn.NetWithPortRange{
			{
				Net:       *net1,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
		},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	assert.Equal(t, "true and outbound and (( ip.DstAddr >= 1.1.1.0 and ip.DstAddr <= 1.1.1.255 and (( tcp.DstPort >= 8000 and tcp.DstPort <= 8002 ) or ( udp.DstPort >= 8000 and udp.DstPort <= 8002 ))) or ( ip.SrcAddr >= 1.1.1.0 and ip.SrcAddr <= 1.1.1.255 and (( tcp.SrcPort >= 8000 and tcp.SrcPort <= 8002 ) or ( udp.SrcPort >= 8000 and udp.SrcPort <= 8002 ))))", filter)
}

func TestWinDivertBuildFilterIncludeInbound(t *testing.T) {
	net1, err := akn.ParseCIDR("1.1.1.1/24")
	require.NoError(t, err)
	f := Filter{
		Direction: DirectionIncoming,
		Include: []akn.NetWithPortRange{
			{
				Net:       *net1,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
		},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	assert.Equal(t, "true and inbound and (( ip.DstAddr >= 1.1.1.0 and ip.DstAddr <= 1.1.1.255 and (( tcp.DstPort >= 8000 and tcp.DstPort <= 8002 ) or ( udp.DstPort >= 8000 and udp.DstPort <= 8002 ))) or ( ip.SrcAddr >= 1.1.1.0 and ip.SrcAddr <= 1.1.1.255 and (( tcp.SrcPort >= 8000 and tcp.SrcPort <= 8002 ) or ( udp.SrcPort >= 8000 and udp.SrcPort <= 8002 ))))", filter)
}

func TestWinDivertBuildFilterIncludeInOut(t *testing.T) {
	net1, err := akn.ParseCIDR("1.1.1.1/24")
	require.NoError(t, err)
	f := Filter{
		Direction: DirectionAll,
		Include: []akn.NetWithPortRange{
			{
				Net:       *net1,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
		},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	assert.Equal(t, "true and (( ip.DstAddr >= 1.1.1.0 and ip.DstAddr <= 1.1.1.255 and (( tcp.DstPort >= 8000 and tcp.DstPort <= 8002 ) or ( udp.DstPort >= 8000 and udp.DstPort <= 8002 ))) or ( ip.SrcAddr >= 1.1.1.0 and ip.SrcAddr <= 1.1.1.255 and (( tcp.SrcPort >= 8000 and tcp.SrcPort <= 8002 ) or ( udp.SrcPort >= 8000 and udp.SrcPort <= 8002 ))))", filter)
}

func TestWinDivertBuildFilterIncludeIpv6(t *testing.T) {
	net1, err := akn.ParseCIDR("::/0")
	require.NoError(t, err)
	f := Filter{
		Direction: DirectionOutgoing,
		Include: []akn.NetWithPortRange{
			{
				Net:       *net1,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
		},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	assert.Equal(t, "true and outbound and (( ipv6.DstAddr >= :: and ipv6.DstAddr <= ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff and (( tcp.DstPort >= 8000 and tcp.DstPort <= 8002 ) or ( udp.DstPort >= 8000 and udp.DstPort <= 8002 ))) or ( ipv6.SrcAddr >= :: and ipv6.SrcAddr <= ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff and (( tcp.SrcPort >= 8000 and tcp.SrcPort <= 8002 ) or ( udp.SrcPort >= 8000 and udp.SrcPort <= 8002 ))))", filter)
}

func TestWinDivertBuildFilterExclude(t *testing.T) {
	net1, err := akn.ParseCIDR("1.1.1.1/24")
	require.NoError(t, err)
	exemptNet, err := akn.ParseCIDR("1.1.1.0")
	require.NoError(t, err)
	f := Filter{
		Direction: DirectionOutgoing,
		Include: []akn.NetWithPortRange{
			{
				Net:       *net1,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
		},
		Exclude: []akn.NetWithPortRange{
			{
				Net:       *exemptNet,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
		},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	assert.Equal(t, "true and outbound and (( ip.DstAddr >= 1.1.1.0 and ip.DstAddr <= 1.1.1.255 and (( tcp.DstPort >= 8000 and tcp.DstPort <= 8002 ) or ( udp.DstPort >= 8000 and udp.DstPort <= 8002 ))) or ( ip.SrcAddr >= 1.1.1.0 and ip.SrcAddr <= 1.1.1.255 and (( tcp.SrcPort >= 8000 and tcp.SrcPort <= 8002 ) or ( udp.SrcPort >= 8000 and udp.SrcPort <= 8002 )))) and ((( ip.DstAddr == 1.1.1.0 )? (( not tcp or tcp.DstPort < 8000 or tcp.DstPort > 8002 ) and ( not udp or udp.DstPort < 8000 or udp.DstPort > 8002 )): true) and (( ip.SrcAddr == 1.1.1.0 )? (( not tcp or tcp.SrcPort < 8000 or tcp.SrcPort > 8002 ) and ( not udp or udp.SrcPort < 8000 or udp.SrcPort > 8002 )): true))", filter)
}

func TestWinDivertBuildFilterMultipleExcludes(t *testing.T) {
	net1, err := akn.ParseCIDR("1.1.1.1/24")
	require.NoError(t, err)
	exemptNet, err := akn.ParseCIDR("1.1.1.0")
	require.NoError(t, err)
	exemptNet2, err := akn.ParseCIDR("1.1.1.1")
	require.NoError(t, err)
	f := Filter{
		Direction: DirectionOutgoing,
		Include: []akn.NetWithPortRange{
			{
				Net:       *net1,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
		},
		Exclude: []akn.NetWithPortRange{
			{
				Net:       *exemptNet,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
			{
				Net:       *exemptNet2,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
		},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	assert.Equal(t, "true and outbound and (( ip.DstAddr >= 1.1.1.0 and ip.DstAddr <= 1.1.1.255 and (( tcp.DstPort >= 8000 and tcp.DstPort <= 8002 ) or ( udp.DstPort >= 8000 and udp.DstPort <= 8002 ))) or ( ip.SrcAddr >= 1.1.1.0 and ip.SrcAddr <= 1.1.1.255 and (( tcp.SrcPort >= 8000 and tcp.SrcPort <= 8002 ) or ( udp.SrcPort >= 8000 and udp.SrcPort <= 8002 )))) and ((( ip.DstAddr == 1.1.1.0 )? (( not tcp or tcp.DstPort < 8000 or tcp.DstPort > 8002 ) and ( not udp or udp.DstPort < 8000 or udp.DstPort > 8002 )): true) and (( ip.SrcAddr == 1.1.1.0 )? (( not tcp or tcp.SrcPort < 8000 or tcp.SrcPort > 8002 ) and ( not udp or udp.SrcPort < 8000 or udp.SrcPort > 8002 )): true) and (( ip.DstAddr == 1.1.1.1 )? (( not tcp or tcp.DstPort < 8000 or tcp.DstPort > 8002 ) and ( not udp or udp.DstPort < 8000 or udp.DstPort > 8002 )): true) and (( ip.SrcAddr == 1.1.1.1 )? (( not tcp or tcp.SrcPort < 8000 or tcp.SrcPort > 8002 ) and ( not udp or udp.SrcPort < 8000 or udp.SrcPort > 8002 )): true))", filter)
}

func TestWinDivertBuildFilterMultipleIncludes(t *testing.T) {
	net1, err := akn.ParseCIDR("1.1.1.1/24")
	require.NoError(t, err)
	net2, err := akn.ParseCIDR("1.1.2.1/24")
	require.NoError(t, err)
	exemptNet, err := akn.ParseCIDR("1.1.1.0")
	require.NoError(t, err)
	f := Filter{
		Direction: DirectionOutgoing,
		Include: []akn.NetWithPortRange{
			{
				Net:       *net1,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
			{
				Net:       *net2,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
		},
		Exclude: []akn.NetWithPortRange{
			{
				Net:       *exemptNet,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
		},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	assert.Equal(t, "true and outbound and (( ip.DstAddr >= 1.1.1.0 and ip.DstAddr <= 1.1.1.255 and (( tcp.DstPort >= 8000 and tcp.DstPort <= 8002 ) or ( udp.DstPort >= 8000 and udp.DstPort <= 8002 ))) or ( ip.SrcAddr >= 1.1.1.0 and ip.SrcAddr <= 1.1.1.255 and (( tcp.SrcPort >= 8000 and tcp.SrcPort <= 8002 ) or ( udp.SrcPort >= 8000 and udp.SrcPort <= 8002 ))) or ( ip.DstAddr >= 1.1.2.0 and ip.DstAddr <= 1.1.2.255 and (( tcp.DstPort >= 8000 and tcp.DstPort <= 8002 ) or ( udp.DstPort >= 8000 and udp.DstPort <= 8002 ))) or ( ip.SrcAddr >= 1.1.2.0 and ip.SrcAddr <= 1.1.2.255 and (( tcp.SrcPort >= 8000 and tcp.SrcPort <= 8002 ) or ( udp.SrcPort >= 8000 and udp.SrcPort <= 8002 )))) and ((( ip.DstAddr == 1.1.1.0 )? (( not tcp or tcp.DstPort < 8000 or tcp.DstPort > 8002 ) and ( not udp or udp.DstPort < 8000 or udp.DstPort > 8002 )): true) and (( ip.SrcAddr == 1.1.1.0 )? (( not tcp or tcp.SrcPort < 8000 or tcp.SrcPort > 8002 ) and ( not udp or udp.SrcPort < 8000 or udp.SrcPort > 8002 )): true))", filter)
}

func TestWinDivertBuildFilterOnlyExclude(t *testing.T) {
	excludeNet, err := akn.ParseCIDR("1.1.1.14")
	require.NoError(t, err)
	f := Filter{
		Direction: DirectionOutgoing,
		Exclude: []akn.NetWithPortRange{
			{
				Net:       *excludeNet,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
		},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	assert.Equal(t, "true and outbound and ((( ip.DstAddr == 1.1.1.14 )? (( not tcp or tcp.DstPort < 8000 or tcp.DstPort > 8002 ) and ( not udp or udp.DstPort < 8000 or udp.DstPort > 8002 )): true) and (( ip.SrcAddr == 1.1.1.14 )? (( not tcp or tcp.SrcPort < 8000 or tcp.SrcPort > 8002 ) and ( not udp or udp.SrcPort < 8000 or udp.SrcPort > 8002 )): true))", filter)
}

func TestWinDivertBuildFilterInterfaces(t *testing.T) {
	filter, err := buildWinDivertFilter(Filter{
		Interfaces: []Interface{{Index: 1}, {Index: 2}, {Index: 3}},
	})
	assert.NoError(t, err)

	assert.Equal(t, "true and outbound and (ifIdx == 1 or ifIdx == 2 or ifIdx == 3)", filter)
}

func TestWinDivertBuildFilterInterfacesAndIncludeOutgoing(t *testing.T) {
	excludeNet, err := akn.ParseCIDR("1.1.1.14")
	require.NoError(t, err)
	f := Filter{
		Direction: DirectionOutgoing,
		Exclude: []akn.NetWithPortRange{
			{
				Net:       *excludeNet,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
		},
		Interfaces: []Interface{{Index: 1}, {Index: 2}, {Index: 3}},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	assert.Equal(t, "true and outbound and (ifIdx == 1 or ifIdx == 2 or ifIdx == 3) and ((( ip.DstAddr == 1.1.1.14 )? (( not tcp or tcp.DstPort < 8000 or tcp.DstPort > 8002 ) and ( not udp or udp.DstPort < 8000 or udp.DstPort > 8002 )): true) and (( ip.SrcAddr == 1.1.1.14 )? (( not tcp or tcp.SrcPort < 8000 or tcp.SrcPort > 8002 ) and ( not udp or udp.SrcPort < 8000 or udp.SrcPort > 8002 )): true))", filter)
}

func TestWinDivertBuildFilterInterfacesAndIncludeInbound(t *testing.T) {
	excludeNet, err := akn.ParseCIDR("1.1.1.14")
	require.NoError(t, err)
	f := Filter{
		Direction: DirectionIncoming,
		Exclude: []akn.NetWithPortRange{
			{
				Net:       *excludeNet,
				Comment:   "",
				PortRange: akn.PortRange{From: 8000, To: 8002},
			},
		},
		Interfaces: []Interface{{Index: 1}, {Index: 2}, {Index: 3}},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	assert.Equal(t, "true and inbound and (ifIdx == 1 or ifIdx == 2 or ifIdx == 3) and ((( ip.DstAddr == 1.1.1.14 )? (( not tcp or tcp.DstPort < 8000 or tcp.DstPort > 8002 ) and ( not udp or udp.DstPort < 8000 or udp.DstPort > 8002 )): true) and (( ip.SrcAddr == 1.1.1.14 )? (( not tcp or tcp.SrcPort < 8000 or tcp.SrcPort > 8002 ) and ( not udp or udp.SrcPort < 8000 or udp.SrcPort > 8002 )): true))", filter)
}

func TestWinDivertBuildFilterDirection(t *testing.T) {
	t.Run("unset", func(t *testing.T) {
		filter, _ := buildWinDivertFilter(Filter{})
		assert.Equal(t, "true and outbound", filter)
	})

	t.Run("outgoing", func(t *testing.T) {
		filter, _ := buildWinDivertFilter(Filter{
			Direction: DirectionOutgoing,
		})
		assert.Equal(t, "true and outbound", filter)
	})

	t.Run("incoming", func(t *testing.T) {
		filter, _ := buildWinDivertFilter(Filter{
			Direction: DirectionIncoming,
		})
		assert.Equal(t, "true and inbound", filter)
	})

	t.Run("all", func(t *testing.T) {
		filter, _ := buildWinDivertFilter(Filter{
			Direction: DirectionAll,
		})
		assert.Equal(t, "true", filter)
	})
}

func TestWinDivertBuildFilterIncludeAnyPortMatchesAllProtocols(t *testing.T) {
	net1, err := akn.ParseCIDR("1.1.1.1/24")
	require.NoError(t, err)
	f := Filter{
		Direction: DirectionOutgoing,
		Include: []akn.NetWithPortRange{
			{
				Net:       *net1,
				PortRange: akn.PortRangeAny,
			},
		},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	// No port specified => no tcp/udp port filter => portless protocols (e.g. ICMP) match too.
	assert.Equal(t, "true and outbound and (( ip.DstAddr >= 1.1.1.0 and ip.DstAddr <= 1.1.1.255 ) or ( ip.SrcAddr >= 1.1.1.0 and ip.SrcAddr <= 1.1.1.255 ))", filter)
}

func TestWinDivertBuildFilterIncludeAnyPortInOut(t *testing.T) {
	net1, err := akn.ParseCIDR("1.1.1.1/24")
	require.NoError(t, err)
	f := Filter{
		Direction: DirectionAll,
		Include: []akn.NetWithPortRange{
			{
				Net:       *net1,
				PortRange: akn.PortRangeAny,
			},
		},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	assert.Equal(t, "true and (( ip.DstAddr >= 1.1.1.0 and ip.DstAddr <= 1.1.1.255 ) or ( ip.SrcAddr >= 1.1.1.0 and ip.SrcAddr <= 1.1.1.255 ))", filter)
}

func TestWinDivertBuildFilterExcludeAnyPortSparesAllProtocols(t *testing.T) {
	excludeNet, err := akn.ParseCIDR("1.1.1.14")
	require.NoError(t, err)
	f := Filter{
		Direction: DirectionOutgoing,
		Exclude: []akn.NetWithPortRange{
			{
				Net:       *excludeNet,
				PortRange: akn.PortRangeAny,
			},
		},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	// No port specified => the excluded address is spared for every protocol.
	assert.Equal(t, "true and outbound and ((( ip.DstAddr == 1.1.1.14 )? false: true) and (( ip.SrcAddr == 1.1.1.14 )? false: true))", filter)
}

func TestWinDivertBuildFilterPortScopedExcludeDoesNotSpareIcmp(t *testing.T) {
	// Reproduces the real-world setup: a portless include on the attack target,
	// plus an auto-added port-scoped exclude for the host's own address. The
	// exclude must spare only its tcp/udp port and leave portless (ICMP) traffic
	// subject to the attack, so `ping` from the host is not silently spared.
	target, err := akn.ParseCIDR("10.0.0.5/32")
	require.NoError(t, err)
	host, err := akn.ParseCIDR("10.0.0.9/32")
	require.NoError(t, err)
	f := Filter{
		Direction: DirectionAll,
		Include: []akn.NetWithPortRange{
			{Net: *target, PortRange: akn.PortRangeAny},
		},
		Exclude: []akn.NetWithPortRange{
			{Net: *host, PortRange: akn.PortRange{From: 8085, To: 8085}},
		},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	assert.Equal(t, "true and (( ip.DstAddr == 10.0.0.5 ) or ( ip.SrcAddr == 10.0.0.5 )) and ((( ip.DstAddr == 10.0.0.9 )? (( not tcp or tcp.DstPort != 8085 ) and ( not udp or udp.DstPort != 8085 )): true) and (( ip.SrcAddr == 10.0.0.9 )? (( not tcp or tcp.SrcPort != 8085 ) and ( not udp or udp.SrcPort != 8085 )): true))", filter)
}

func TestWinDivertBuildFilterExcludeLoopback(t *testing.T) {
	net1, err := akn.ParseCIDR("1.1.1.1/32")
	require.NoError(t, err)
	f := Filter{
		Direction:       DirectionAll,
		ExcludeLoopback: true,
		Include: []akn.NetWithPortRange{
			{Net: *net1, PortRange: akn.PortRange{From: 80, To: 80}},
		},
	}

	filter, err := buildWinDivertFilter(f)
	assert.NoError(t, err)

	assert.Equal(t, "true and not loopback and (( ip.DstAddr == 1.1.1.1 and (( tcp.DstPort == 80 ) or ( udp.DstPort == 80 ))) or ( ip.SrcAddr == 1.1.1.1 and (( tcp.SrcPort == 80 ) or ( udp.SrcPort == 80 ))))", filter)
}

func TestWinDivertBuildFilterIncludesLoopbackByDefault(t *testing.T) {
	filter, err := buildWinDivertFilter(Filter{Direction: DirectionAll})
	assert.NoError(t, err)
	assert.Equal(t, "true", filter)
}

func TestWinDivertBuildFilterExcludePorts(t *testing.T) {
	net1, err := akn.ParseCIDR("1.1.1.1/32")
	require.NoError(t, err)
	f := Filter{
		Direction:    DirectionAll,
		Exclude:      []akn.NetWithPortRange{{Net: *net1, PortRange: akn.PortRangeAny}},
		ExcludePorts: []akn.PortRange{{From: 3389, To: 3389}, {From: 8000, To: 8100}},
	}

	filter, err := buildWinDivertFilter(f)
	require.NoError(t, err)

	// No address tests, and portless protocols (e.g. ICMP) stay affected.
	assert.Equal(t, "true"+
		" and ((( ip.DstAddr == 1.1.1.1 )? false: true) and (( ip.SrcAddr == 1.1.1.1 )? false: true))"+
		" and ("+
		"(( not tcp or ( tcp.DstPort != 3389 and tcp.SrcPort != 3389 )) and ( not udp or ( udp.DstPort != 3389 and udp.SrcPort != 3389 )))"+
		" and (( not tcp or ( ( tcp.DstPort < 8000 or tcp.DstPort > 8100 ) and ( tcp.SrcPort < 8000 or tcp.SrcPort > 8100 ) )) and ( not udp or ( ( udp.DstPort < 8000 or udp.DstPort > 8100 ) and ( udp.SrcPort < 8000 or udp.SrcPort > 8100 ) )))"+
		")", filter)
}

func TestFilterStringListsExcludedPorts(t *testing.T) {
	var sb strings.Builder
	f := Filter{ExcludePorts: []akn.PortRange{{From: 3389, To: 3389}, {From: 8000, To: 8100}}}
	f.writeStringForFilters(&sb)
	assert.Contains(t, sb.String(), "but not from/to ports:\n 3389\n 8000-8100\n")
}

func TestLastLine(t *testing.T) {
	assert.Equal(t, "", lastLine(""))
	assert.Equal(t, "error: filter syntax error", lastLine("Mode: 'delay'\r\nerror: filter syntax error\r\n\r\n"))
	assert.Equal(t, "Delay time must not be empty in delay mode.", lastLine("Mode: 'delay'\nDelay time must not be empty in delay mode."))
}

func TestWdnaExitError(t *testing.T) {
	err := errors.New("exit status 1")
	assert.EqualError(t, wdnaExitError(err, "Mode: 'delay'\n", "error: filter syntax error\n"), "wdna.exe exited before the WinDivert service started: error: filter syntax error: exit status 1")
	assert.EqualError(t, wdnaExitError(err, "Delay time must not be empty in delay mode.", ""), "wdna.exe exited before the WinDivert service started: Delay time must not be empty in delay mode.: exit status 1")
	assert.EqualError(t, wdnaExitError(nil, "", ""), "wdna.exe exited before the WinDivert service started")
}
