# Changelog

## v0.7.5

- fix: the log file moved to `%PROGRAMDATA%\Steadybit GmbH\Steadybit Windows Host Extension\extension-host-windows.log`, in a folder the installer creates so that only SYSTEM and administrators can open it. Before, the extension wrote it to `%PROGRAMDATA%\Steadybit GmbH`, where any user can read it and create files. Log files of earlier versions stay where they are. If the new folder already exists and is not owned by SYSTEM or an administrator, the installer renames it to `...untrusted-<timestamp>`; if it is a link, the installation fails

## v0.7.4

### Dependency updates

- github.com/steadybit/action-kit/go/action_kit_test v1.4.17 → v1.4.19

## v0.7.3

### Dependency updates

- github.com/steadybit/discovery-kit/go/discovery_kit_api v1.8.0 → v1.9.0
- golang.org/x/net v0.63.0 → v0.64.0
- golang.org/x/sys v0.50.0 → v0.51.0

## v0.7.2

- fix: "Stress CPU", "Stress IO" and "Fill memory" fail when their tool exits with an error before the attack ends, naming the tool, its exit error and the end of its output, instead of ending as if the attack had succeeded
- fix: the "Stress CPU" errors say "1% to 100%" instead of "1%% to 100%%" and list the accepted priority value "AboveNormal" instead of "Above Normal"
- fix: the fill memory "Mode" description names its options "Fill and meet specified usage" and "Fill the specified amount" in double quotes
- fix: grammar of the fill disk method description ("Should the disk be filled at once or over time?")
- fix: texts quote values and labels with double quotes instead of single quotes
- fix: the fill disk block size label is shorter and no longer shows backticks: Block size in MB (only for method "Over time")
- fix: shorter description of the fill disk mode, like the Linux host
- fix: "Trigger shutdown host" is now "Trigger host shutdown"
- fix: "Corrupt outgoing packets" and its "Packet corruption" parameter said "packages"; the DNS port parameter of "Block DNS" has a description
- fix: sentence case for all user-visible labels, following the [wording guide](https://github.com/steadybit/extension-kit/blob/main/docs/wording.md)

### Dependency updates

- github.com/cenkalti/backoff/v7 v7.0.3 (added)
- github.com/getkin/kin-openapi v0.153.0 → v0.154.0
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.31.0 → v2.34.0
- github.com/steadybit/action-kit/go/action_kit_commons v1.16.1 → v1.16.5
- github.com/steadybit/action-kit/go/action_kit_sdk v1.4.3 → v1.4.4
- github.com/steadybit/discovery-kit/go/discovery_kit_sdk v1.6.0 → v1.6.1
- github.com/steadybit/extension-kit v1.13.2 → v1.13.4
- go.opentelemetry.io/auto/sdk v1.2.1 → v1.2.2
- go.opentelemetry.io/otel/* v1.47.0 → v1.48.0 (7 modules)
- go.yaml.in/yaml/v3 v3.0.5 → v3.0.6
- golang.org/x/exp v0.0.0-20260908205506-85c1c2202aba → v0.0.0-20261113113407-e3970619a1a4
- golang.org/x/net v0.62.0 → v0.63.0
- google.golang.org/genproto/* v0.0.0-20260928230214-8a89bd6388cc → v0.0.0-20261202194610-22e8acf14972 (2 modules)
- google.golang.org/grpc v1.84.0 → v1.85.0

## v0.7.1

- chore(deps): update discovery_kit_sdk to v1.6.0
- fix: targets no longer disappear while the extension runs its first discovery after a restart. Until that discovery has finished, the extension tells the agent that it is not ready yet instead of reporting no targets, and the agent keeps the targets it already had. Needs [agent 2.5.1](https://changelog.steadybit.com/#agent-2.5.1) or later.

## v0.7.0

- build(deps): bump github.com/elastic/go-sysinfo from 1.15.5 to 1.16.0
- chore(deps): bump extension-kit to v1.13.1 and discovery-kit SDK to v1.5.1
- chore(deps): update action_kit_sdk to v1.4.3 and discovery_kit_sdk to v1.5.2
- chore(deps): update discovery_kit_sdk to v1.5.3
- feat: exclude ports, network interface help and troubleshooting cheatsheet (#244)
- feat: new `Exclude Ports` (`excludePort`) parameter on the WinDivert-based network attacks (delay, blackhole, package loss, package corruption) — spare tcp/udp traffic to/from the given ports or port ranges (e.g. `3389` or `8000-8100`) on every address. Excludes always take precedence over the include restrictions.
- fix: keep parameter tooltips within the 255 characters the platform shows (#257)

## v0.6.0

Behavior change: The corrupt packets will not fix the checksum anymore aligning the behavior with the network attacks for Linux.

- feat: list the interfaces as an index column followed by the name, like netsh and Get-NetIPInterface
- feat: report the BIOS UUID of the host as host.bios.uuid (#252)
- feat: run the processes of each attack in a job object, ended with the extension
- feat: show the name of the network interface next to its index in the attack summary
- feat: stop wdna through its stop event and reject a second network attack
- feat: update WinDivert to v0.1.1 and ship windivertctl next to wdna
- fix: decode taskkill's reason from the OEM code page and drop its closing period
- fix: delete the fill file of a disk fill also when the extension dies
- fix: do not print the GitHub token when downloading WinDivert
- fix: explain why a graceful stop process fails for services and other processes without a window
- fix: hint at a forced stop only when it could end the process
- fix: keep a broken or stale time travel record from blocking later time travels, and release the fill file when stopping its processes fails
- fix: log the output of wdna.exe and report why it failed to start
- fix: restart the extension service after a crash
- fix: retry a failed time travel revert on the next start instead of blocking time travels until a restart
- fix: revert a leftover time travel only once, so one started after the restart is never taken for it
- fix: revert a time travel and remove QoS policies at startup when the extension died during the attack
- fix: revert the leftovers of a crashed extension in the background, and simplify the time travel and disk fill code
- fix: update WinDivert to v0.1.2, whose corrupt attack no longer crashes the host
- refactor: leave the clock to the time service after a reboot instead of keeping the time travel record, and shorten comments
- refactor: shorten the graceful stop error code and comments

## v0.5.4

- fix: don't fail the stop process attack on a process that is already exiting

## v0.5.3

- fix: update WinDivert to v0.0.17 so delay, drop and corrupt attacks no longer stop all traffic

## v0.5.2

- fix: let a fatal error during a service stop wait for the action rollback
- fix: report startup readiness and fatal errors to the Windows SCM
- fix: roll back running actions when the Windows service stops
- fix: stop the Windows service without error 1067

## v0.5.1

- chore: list the Visual C++ runtime in the third-party licenses
- ci: remove the e2e workflow
- fix(build): check the WinDivert files instead of an unset exit code
- fix(build): unpack WinDivert without Expand-Archive and fail on a broken package
- fix: do not crash or hang when devzero or dd fails to start in fill disk
- fix: fail on network interfaces that do not exist on the host
- fix: leave a running network attack alone when a late stop of a failed start arrives
- fix: restart the time service when time travel fails to shift the clock
- fix: revert what a failed network attack start applied
- fix: ship the Visual C++ runtime in the extension zip, too
- fix: ship the Visual C++ runtime with wdna and coreutils
- fix: stop fill disk after a failed start and end dd before removing its file

## v0.5.0

- **Behaviour change** — the extension only accepts connections from the same host (`localhost`) by default. An agent on another host needs `STEADYBIT_EXTENSION_BIND_ADDRESS=0.0.0.0`, see "Accepting connections from other hosts" in the README.
- build(deps): bump the steadybit group with 2 updates
- ci: CLA check with a GitHub App token (#229)
- ci: SonarQube Cloud analysis without a stored token (#232)
- feat: bind the extension to localhost by default (#230)
- fix: dispatch the dev demo refresh by workflow file name (#235)
- fix: reject limit bandwidth on Windows Home editions
- perf: check and stop stress and fill attacks without PowerShell
- perf: create, remove and list limit bandwidth policies through WMI
- perf: only clean up QoS policies when leftovers are possible
- perf: resolve hostnames with DnsQuery instead of Resolve-DnsName
- perf: shift the clock and control w32time without PowerShell
- perf: start and stop network attacks without PowerShell
- refactor: drop the SYSTEM scheduled task wrapper and PowerShell argument escaping

## v0.4.3

- build(deps): bump github.com/steadybit/discovery-kit/go/discovery_kit_sdk
- build(deps): bump golang.org/x/sys from 0.49.0 to 0.50.0
- ci: export the pinned WinDivert version to the build
- ci: run Snyk through extension-kit's setup-snyk action

## v0.4.2

- build(deps): bump the steadybit group with 2 updates
- chore(deps): bump golang.org/x/net to v0.62.0
- feat: name the Additional Settings group of the remaining advanced parameters
- feat: network attacks show their traffic filters in a "Traffic Filter" group and Fill Disk its method settings in a "Fill Behavior" group on platforms that support parameter groups; Limit Outgoing Bandwidth shows Ports with its other filters
- feat: show Ports of Limit Outgoing Bandwidth with the other traffic filters
- feat: show the fill disk method settings in a group
- feat: show the traffic filters of network attacks in a group
- refa: rename the fill memory Megabytes unit label to MiB (#221)

## v0.4.1

- build(deps): bump github.com/steadybit/action-kit/go/action_kit_commons
- build(deps): bump github.com/steadybit/action-kit/go/action_kit_test
- build(deps): bump github.com/steadybit/extension-kit

## v0.4.0

- feat: add the *Block Localhost Traffic* option to Block Traffic (#211, #213). It is enabled by default, so Block Traffic keeps blocking matching localhost traffic as before; disable it to leave localhost traffic (`127.0.0.0/8`, `::1` and traffic to the host's own IPs) untouched. The extension's own ports stay reachable on localhost.
- fix: shorten the Block Localhost Traffic description (#215)
- build(deps): bump github.com/steadybit/action-kit/go/action_kit_commons
- test: increase unit test coverage

## v0.3.9

- build(deps): bump github.com/steadybit/action-kit/go/action_kit_test
- chore(deps): build with go 1.26 until staticcheck supports go 1.27.2
- chore(deps): build with go 1.27 and pin staticcheck to a go 1.27.2 compatible commit
- chore(deps): bump golang.org/x/net to v0.61.0
- fix: report unresolvable hostnames by name in network attacks

## v0.3.8

- Add OpenTelemetry tracing support
- Match source as well as destination in network attack filters
- Update dependencies

## v0.3.7

- build(deps): bump github.com/stretchr/testify from 1.11.1 to 1.12.0
- chore(deps): bump steadybit kits and drop Go patch pin (#198)

## v0.3.6

- build(deps): bump github.com/steadybit/action-kit/go/action_kit_commons

## v0.3.5

- feat: support filtering targets out of discovery
- fix: use gcp.zone instead of google.zone as availability zone fallback attribute (#196)

## v0.3.4

- chore(deps): update dependencies

## v0.3.3

- fix: WinDivert-based network attacks (delay, blackhole, package loss, package corruption) now also affect protocols without ports (e.g. ICMP) when no port is specified. The filter previously matched only `tcp`/`udp` packets, so portless traffic such as `ping` slipped through the attack. Port-scoped excludes now also only spare their tcp/udp port and no longer spare all ICMP traffic to/from the excluded address.
- fix: the build information log line (and other early startup logs) is no longer dropped from the on-disk log / Windows Event Log — the log writer is now attached synchronously before startup logging instead of in a background goroutine.

## v0.3.2

- build(deps): bump actions/setup-go from 6 to 7
- build(deps): bump github.com/steadybit/action-kit/go/action_kit_commons
- ci: skip build on .trivyignore.yml-only changes [skip ci]

## v0.3.1

- build(deps): bump github.com/steadybit/action-kit/go/action_kit_commons
- build(deps): bump golang.org/x/sys from 0.46.0 to 0.47.0
- build(deps): bump softprops/action-gh-release from 2.6.1 to 3.0.1
- refactor: register extension index via exthttp.RegisterRevisionedHandler (#188)

## v0.3.0

- feat: new `Exclude Hostnames` (`excludeHostname`) and `Exclude IPs/CIDRs` (`excludeIp`) parameters on the WinDivert-based network attacks (delay, blackhole, package loss, package corruption) — affect all traffic except the given hosts or IPs/CIDRs. Excludes always take precedence over the include restrictions. The existing filter parameters are relabeled to `Include Hostnames`, `Include IPs/CIDRs` and `Include Ports` to make the distinction explicit. The bandwidth attack is not covered: Windows QoS policies only support include-style match conditions.
- Update Go to 1.26.5
- Update dependencies

## v0.2.14

- build(deps): bump github.com/steadybit/action-kit/go/action_kit_commons
- chore(deps): bump golang.org/x/net to v0.55.0 (CVE-2026-39821) (#169)

## v0.2.13

- build(deps): bump github.com/steadybit/action-kit/go/action_kit_commons
- build(deps): bump golang.org/x/sys from 0.44.0 to 0.45.0
- chore: update to go 1.26.4
- feat: add weekly auto patch-release workflow

## v0.2.12

- Support discovery group attribute via `STEADYBIT_EXTENSION_DISCOVERY_GROUP` env var — when set, the extension adds `steadybit.group=<value>` to every discovered target
- Update dependencies

## v0.2.11

- Bump Go to 1.26.3
- Update dependencies

## v0.2.10

- Fixed version handling - all definitions returned by the extension now return a valid semver version string instead
  of "unknown". If you had installed the extension before, please make sure to delete existing definitions in the
  platform after upgrading by visiting "Settings" -> "Extensions" and deleting the existing extension definitions. This
  is required to make sure that the platform correctly detects new versions of the definitions provided by the extension.

## v0.2.9

- Bump Go to 1.26.2
- Update dependencies
- Fix windows installer to correctly detect the system architecture

## v0.2.8

- Update dependencies

## v0.2.7

- The stop process action reports an error if stopping the process is unsuccessful
- The stop process action now correctly correlates parallel executions by their ID
- If the extension runs with SYSTEM privileges, external tools are now directly executed, and not via a one-off SYSTEM task
- Support if-none-match for the extension list endpoint
- Update dependencies

## v0.2.6

 - fix: correctly handle svc.Interrogate

## v0.2.5

 - Update dependencies

## v0.0.1 (next)

 - Initial release
