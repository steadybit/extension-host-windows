<#
    Installs, upgrades, repairs and uninstalls the extension MSI on this machine and checks that the settings in
    HKLM\SOFTWARE\Steadybit GmbH\SteadybitWindowsHostExtension\Environment survive, that the port earlier installers
    kept in a machine-wide variable is moved there, and that the extension uses them.

    Destructive: removes any installed Steadybit Windows Host Extension and its settings. Needs an elevated shell.
    Usage: .\msi-upgrade-test.ps1 -Msi .\dist\steadybit-extension-host-windows.msi
#>
param(
    [Parameter(Mandatory = $true)][string]$Msi,
    [string]$PreviousVersion = 'v0.7.2'
)

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$Msi = (Resolve-Path $Msi).Path
$tempRoot = if ($env:RUNNER_TEMP) { $env:RUNNER_TEMP } else { [System.IO.Path]::GetTempPath() }
$work = Join-Path $tempRoot 'steadybit-msi-upgrade-test'
New-Item -ItemType Directory -Force $work | Out-Null

$settingsKey = 'HKLM:\SOFTWARE\Steadybit GmbH\SteadybitWindowsHostExtension\Environment'
$service = 'SteadybitWindowsHostExtension'
$dataDir = Join-Path $env:ProgramData 'Steadybit GmbH'
$failures = New-Object System.Collections.Generic.List[string]

function Step($name) { Write-Host "`n=== $name ===" }

function Check($condition, $message) {
    if ($condition) { Write-Host "  ok   $message" }
    else { Write-Host "  FAIL $message"; $failures.Add($message) }
}

function Invoke-Msi([string[]]$arguments, [string]$log, [int[]]$expected = @(0, 3010)) {
    $logPath = Join-Path $work $log
    $p = Start-Process msiexec.exe -ArgumentList ($arguments + @('/qn', '/l*v', "`"$logPath`"")) -Wait -PassThru
    Check ($expected -contains $p.ExitCode) "msiexec $($arguments[0]) $(Split-Path -Leaf $arguments[1]) exited with $($p.ExitCode) (expected $($expected -join '/'))"
}

function Get-InstalledExtension {
    Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*' |
        Where-Object DisplayName -eq 'Steadybit Windows Host Extension'
}

function Reset-Machine {
    foreach ($product in @(Get-InstalledExtension)) {
        Start-Process msiexec.exe -ArgumentList @('/x', $product.PSChildName, '/qn') -Wait | Out-Null
    }
    if (Test-Path $settingsKey) { Remove-Item -Recurse -Force $settingsKey }
    if (Test-Path $dataDir) { Remove-Item -Recurse -Force $dataDir }
    [Environment]::SetEnvironmentVariable('STEADYBIT_EXTENSION_PORT', $null, 'Machine')
}

function Get-PreviousMsi {
    $dir = Join-Path $work $PreviousVersion
    if (-not (Test-Path $dir)) {
        New-Item -ItemType Directory -Force $dir | Out-Null
        $base = "https://windows-registry.steadybit.com/steadybit-extension-host-windows/windows-host-extension-$PreviousVersion"
        $zip = Join-Path $dir 'package.zip'
        Invoke-WebRequest "$base.zip" -OutFile $zip -UseBasicParsing
        Invoke-WebRequest "$base.sha256" -OutFile "$zip.sha256" -UseBasicParsing
        $expected = ((Get-Content -Raw "$zip.sha256").Trim() -split '\s+')[0]
        if ((Get-FileHash $zip -Algorithm SHA256).Hash -ne $expected.ToUpper()) { throw "Checksum mismatch for $zip" }
        Expand-Archive $zip -DestinationPath $dir -Force
    }
    return (Get-ChildItem $dir -Filter *.msi | Select-Object -First 1).FullName
}

function Assert-Settings($expected, [string]$context) {
    $key = Get-Item $settingsKey -ErrorAction SilentlyContinue
    Check ([bool]$key) "$context`: settings key exists"
    if (-not $key) { return }
    foreach ($name in $expected.Keys) {
        $actual = [string]$key.GetValue($name)
        Check ($actual -ceq $expected[$name]) "$context`: $name is '$($expected[$name])' (got '$actual')"
    }
}

function Get-ForeignSids([string]$path) {
    @((Get-Acl -LiteralPath $path).GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]) |
        ForEach-Object { $_.IdentityReference.Value } | Where-Object { $_ -notin 'S-1-5-18', 'S-1-5-32-544' } | Sort-Object -Unique)
}

# What the previous version created below the folder inherited the ProgramData ACL, which lets every user read it and
# create files.
function Assert-DataFolderLocked([string]$context) {
    if (-not (Test-Path $dataDir)) { Check $false "$context`: $dataDir exists"; return }
    Write-Host "  ($context`: $((Get-Acl $dataDir).Sddl))"
    Check (Get-Acl $dataDir).AreAccessRulesProtected "$context`: $dataDir does not inherit from ProgramData"
    $foreign = Get-ForeignSids $dataDir
    Check ($foreign.Count -eq 0) "$context`: $dataDir grants access only to SYSTEM and Administrators (also $($foreign -join ','))"
    $items = @(Get-ChildItem $dataDir -Recurse -Force)
    $open = @($items | Where-Object { (Get-ForeignSids $_.FullName).Count -gt 0 } | ForEach-Object FullName)
    Check ($open.Count -eq 0) "$context`: none of the $($items.Count) items below $dataDir grants access to others ($($open -join ', '))"
}

function Assert-Locked([string]$context) {
    $acl = Get-Acl $settingsKey
    # As SIDs: "ALL APPLICATION PACKAGES", inherited from HKLM\SOFTWARE, cannot be translated from its name.
    $sids = @($acl.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]) | ForEach-Object { $_.IdentityReference.Value } | Sort-Object -Unique)
    Write-Host "  ($context`: $($acl.Sddl))"
    Check $acl.AreAccessRulesProtected "$context`: the settings key does not inherit from its parent"
    Check (($sids -join ',') -eq 'S-1-5-18,S-1-5-32-544') "$context`: the settings key grants only SYSTEM and Administrators (got $($sids -join ','))"
}

function Assert-Listening([int]$port, [string]$context) {
    $deadline = (Get-Date).AddSeconds(60)
    $answered = $false
    do {
        try { Invoke-WebRequest "http://localhost:$port/" -UseBasicParsing -TimeoutSec 5 | Out-Null; $answered = $true }
        catch { Start-Sleep -Seconds 2 }
    } until ($answered -or (Get-Date) -gt $deadline)
    Check $answered "$context`: the extension answers on port $port"
}

Step "Upgrade from $PreviousVersion moves a changed port into the settings key"
Reset-Machine
Invoke-Msi @('/i', (Get-PreviousMsi)) 'install-previous.log'
[Environment]::SetEnvironmentVariable('STEADYBIT_EXTENSION_PORT', '8086', 'Machine')
Invoke-Msi @('/i', $Msi) 'upgrade.log'
Assert-Settings ([ordered]@{ STEADYBIT_EXTENSION_PORT = '8086' }) 'upgrade'
Assert-Locked 'upgrade'
Check ($null -eq [Environment]::GetEnvironmentVariable('STEADYBIT_EXTENSION_PORT', 'Machine')) 'upgrade: machine-wide STEADYBIT_EXTENSION_PORT removed'
Assert-Listening 8086 'upgrade'
Assert-DataFolderLocked 'upgrade'

Step 'Values set by hand reach the extension and survive a repair'
Set-ItemProperty $settingsKey -Name STEADYBIT_EXTENSION_PORT -Value '8087'
Set-ItemProperty $settingsKey -Name STEADYBIT_EXTENSION_HEALTH_PORT -Value '8082'
Restart-Service $service
Assert-Listening 8087 'value set by hand'
Invoke-Msi @('/fa', $Msi) 'repair.log'
Assert-Settings ([ordered]@{ STEADYBIT_EXTENSION_PORT = '8087'; STEADYBIT_EXTENSION_HEALTH_PORT = '8082' }) 'repair'
Assert-Listening 8087 'repair'

Step 'A port passed to the installer replaces only the port'
Invoke-Msi @('/i', $Msi, 'REINSTALL=ALL', 'REINSTALLMODE=vomus', 'STEADYBIT_EXTENSION_PORT=8088') 'repair-new-port.log'
Assert-Settings ([ordered]@{ STEADYBIT_EXTENSION_PORT = '8088'; STEADYBIT_EXTENSION_HEALTH_PORT = '8082' }) 'new port'
Assert-Listening 8088 'new port'

Step 'An installer whose user may not read the settings keeps them'
# A double-clicked installer runs everything but its SYSTEM actions with the user's limited token, even after the UAC
# prompt. Taking Administrators' read access away gives this elevated test the same situation. Administrators keep the
# right to change the DACL, so the test can restore it. Not Get-Acl/Set-Acl: they open the key for reading.
function Set-SettingsDacl([string]$sddl) {
    $hklm = [Microsoft.Win32.RegistryKey]::OpenBaseKey('LocalMachine', 'Registry64')
    $key = $hklm.OpenSubKey('SOFTWARE\Steadybit GmbH\SteadybitWindowsHostExtension\Environment', 'ReadWriteSubTree', [System.Security.AccessControl.RegistryRights]'ChangePermissions, ReadPermissions')
    $security = New-Object System.Security.AccessControl.RegistrySecurity
    $security.SetSecurityDescriptorSddlForm($sddl, 'Access')
    $key.SetAccessControl($security)
    $key.Close()
}
Set-SettingsDacl 'D:P(A;CI;KA;;;SY)(A;;RCWD;;;BA)'
Invoke-Msi @('/fa', $Msi) 'repair-unreadable.log'
$sddl = (Get-Acl $settingsKey).Sddl
Check ($sddl -like '*(A;CI;KA;;;BA)*') "unreadable settings: the installer gave Administrators their access back (got $sddl)"
# In case it did not, so the checks below can read the key.
Set-SettingsDacl 'D:P(A;CI;KA;;;SY)(A;CI;KA;;;BA)'
Assert-Settings ([ordered]@{ STEADYBIT_EXTENSION_PORT = '8088'; STEADYBIT_EXTENSION_HEALTH_PORT = '8082' }) 'unreadable settings'
Assert-Listening 8088 'unreadable settings'

Step 'Uninstall keeps the settings, a reinstall uses them'
Invoke-Msi @('/x', $Msi) 'uninstall.log'
Assert-Settings ([ordered]@{ STEADYBIT_EXTENSION_PORT = '8088' }) 'uninstall'
Invoke-Msi @('/i', $Msi) 'reinstall.log'
Assert-Listening 8088 'reinstall'

Step 'Fresh install uses port 8085'
Reset-Machine
Invoke-Msi @('/i', $Msi) 'fresh.log'
Assert-Settings ([ordered]@{ STEADYBIT_EXTENSION_PORT = '8085' }) 'fresh install'
Assert-Locked 'fresh install'
Assert-Listening 8085 'fresh install'
Assert-DataFolderLocked 'fresh install'

Reset-Machine
if ($failures.Count -gt 0) {
    Write-Host "`n$($failures.Count) check(s) failed:"
    $failures | ForEach-Object { Write-Host "  - $_" }
    exit 1
}
Write-Host "`nAll checks passed."
