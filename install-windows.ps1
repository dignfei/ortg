#requires -Version 5.1
[CmdletBinding()]
param([string] $BinaryPath)

$ErrorActionPreference = 'Stop'

if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) {
    throw 'Run this installer in Windows PowerShell.'
}

# A packaged process can see private files and registry writes as if they were public.
if (-not ('Ortg.Install.WindowsPackage' -as [type])) {
    Add-Type -Namespace Ortg.Install -Name WindowsPackage -MemberDefinition @'
[System.Runtime.InteropServices.DllImport("kernel32.dll")]
public static extern int GetCurrentPackageFullName(ref uint length, System.IntPtr name);
'@
}
[uint32] $packageNameLength = 0
if ([Ortg.Install.WindowsPackage]::GetCurrentPackageFullName([ref] $packageNameLength, [IntPtr]::Zero) -ne 15700) {
    throw 'Open PowerShell from the Windows Start menu, outside the Codex app, and rerun this installer.'
}

$codex = (Get-Command codex -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1).Source
if (-not $codex -and (Get-Command Get-AppxPackage -ErrorAction SilentlyContinue)) {
    $package = Get-AppxPackage -Name OpenAI.Codex | Select-Object -First 1
    if ($package) {
        $codex = Join-Path $package.InstallLocation 'app\resources\codex.exe'
    }
}
if (-not $codex -or -not (Test-Path -LiteralPath $codex -PathType Leaf)) {
    throw 'Install Codex for Windows or put the Codex CLI on PATH, then rerun this installer.'
}

$manifest = Get-Content -LiteralPath (Join-Path $PSScriptRoot '.codex-plugin\plugin.json') -Raw -Encoding UTF8 | ConvertFrom-Json
$bin = Join-Path ([Environment]::GetFolderPath('UserProfile')) '.ortg\bin'
$exe = Join-Path $bin 'ortg.exe'
$stage = Join-Path $bin ('ortg-' + [Guid]::NewGuid() + '.new.exe')

function Add-OrtgToPath([string] $path) {
    $entries = @($path -split ';' | Where-Object { $_ -and [Environment]::ExpandEnvironmentVariables($_.Trim('"').TrimEnd('\')) -ne $bin })
    return (@($bin) + $entries) -join ';'
}

$oldProcessPath = $env:Path
$oldCGO = $env:CGO_ENABLED
$oldGOOS = $env:GOOS
$finished = $false
New-Item -ItemType Directory -Path $bin -Force | Out-Null
try {
    if ($BinaryPath) {
        Copy-Item -LiteralPath $BinaryPath -Destination $stage
    } elseif ($PSScriptRoot -match '^\\\\(?:wsl\.localhost|wsl\$)\\([^\\]+)(\\.*)$') {
        # Windows Go cannot lock go.mod over the WSL share.
        $distro = $Matches[1]
        $source = $Matches[2].Replace('\', '/')
        $arch = switch ([Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()) {
            X64 { 'amd64' }
            X86 { '386' }
            Arm64 { 'arm64' }
            default { throw 'Unsupported Windows architecture for the WSL build.' }
        }
        $wsl = (Get-Command wsl.exe -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
        $wslStage = & $wsl --distribution $distro --exec wslpath -a -u $stage
        if ($LASTEXITCODE -ne 0 -or -not $wslStage) { throw 'WSL could not resolve the Windows install directory.' }
        & $wsl --distribution $distro --cd $source --exec env CGO_ENABLED=0 GOOS=windows "GOARCH=$arch" go build -ldflags '-s -w' -o $wslStage .
        if ($LASTEXITCODE -ne 0) { throw "ORTG build failed. Make sure Go 1.27 is on PATH in $distro." }
    } else {
        $go = Get-Command go -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
        if (-not $go) { throw 'Install Go 1.27 or supply a matching Windows build with -BinaryPath.' }
        $env:CGO_ENABLED = '0'
        $env:GOOS = 'windows'
        Push-Location -LiteralPath $PSScriptRoot
        try {
            & $go.Source build -ldflags '-s -w' -o $stage .
            if ($LASTEXITCODE -ne 0) { throw 'ORTG build failed.' }
        } finally {
            Pop-Location
        }
    }

    $request = '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"ortg-windows-installer","version":"1"}}}'
    $reply = $request | & $stage mcp
    if ($LASTEXITCODE -ne 0) { throw 'The Windows binary could not start its MCP server.' }
    $info = ($reply | ConvertFrom-Json).result.serverInfo
    if ($info.name -ne 'ortg' -or $info.version -ne $manifest.version) {
        throw "The Windows binary must match ORTG version $($manifest.version) in this checkout."
    }

    if (-not (Test-Path -LiteralPath $exe) -or (Get-FileHash -LiteralPath $exe).Hash -ne (Get-FileHash -LiteralPath $stage).Hash) {
        $backup = Join-Path $bin ('ortg-' + [Guid]::NewGuid() + '.previous.exe')
        if (Test-Path -LiteralPath $exe) {
            Move-Item -LiteralPath $exe -Destination $backup
        }
        try {
            Move-Item -LiteralPath $stage -Destination $exe
        } catch {
            if (Test-Path -LiteralPath $backup) { Move-Item -LiteralPath $backup -Destination $exe }
            throw
        }
        if (Test-Path -LiteralPath $backup) { Remove-Item -LiteralPath $backup -ErrorAction SilentlyContinue }
    }

    $userPath = Add-OrtgToPath ([Environment]::GetEnvironmentVariable('Path', 'User'))
    $env:Path = [Environment]::GetEnvironmentVariable('Path', 'Machine') + ';' + $userPath
    if ((Get-Command ortg.exe -CommandType Application | Select-Object -First 1).Source -ne $exe) {
        throw 'Another ortg.exe takes precedence on the system PATH.'
    }
    $env:Path = Add-OrtgToPath $oldProcessPath

    & $codex plugin marketplace add $PSScriptRoot
    if ($LASTEXITCODE -ne 0) { throw 'Could not register the local ORTG marketplace.' }
    $installed = & $codex plugin add ortg@ortg --json
    if ($LASTEXITCODE -ne 0 -or ($installed | ConvertFrom-Json).version -ne $manifest.version) {
        throw 'Codex did not install the expected ORTG plugin version.'
    }
    $list = & $codex mcp list --json
    if ($LASTEXITCODE -ne 0) { throw 'Could not verify Codex MCP registration.' }
    $servers = @((ConvertFrom-Json ($list -join "`n")) | Where-Object name -eq 'ortg')
    if ($servers.Count -ne 1 -or -not $servers[0].enabled -or $servers[0].transport.command -ne 'ortg' -or
        $servers[0].transport.env.ORTG_AGENT -ne 'codex' -or $servers[0].transport.env_vars -notcontains 'CODEX_HOME') {
        throw 'Expected one enabled ORTG plugin MCP server with the Codex host environment.'
    }

    [Environment]::SetEnvironmentVariable('Path', $userPath, 'User')
    $finished = $true
    Write-Output "Installed ORTG $($manifest.version) at $exe."
    Write-Output 'Fully restart Codex. Review and trust ORTG hooks if prompted.'
} finally {
    $env:CGO_ENABLED = $oldCGO
    $env:GOOS = $oldGOOS
    if (-not $finished) { $env:Path = $oldProcessPath }
    if (Test-Path -LiteralPath $stage) { Remove-Item -LiteralPath $stage -ErrorAction SilentlyContinue }
}
