#Requires -Version 5.1
<#
.SYNOPSIS
    OmniViewPlus agent installer for Windows.
.DESCRIPTION
    Downloads ovp-agent from the hub (falling back to GitHub Releases),
    verifies its SHA-256 and runs "ovp-agent install", which copies the
    binary to %ProgramFiles%\OmniViewPlus\agent and registers the
    OmniViewPlusAgent service.

    Runs on Windows PowerShell 5.1 and PowerShell 7, from an elevated
    (Administrator) prompt.

    What the downloads are checked against:
    - From the hub: the hub's /dl/SHA256SUMS. The hub generates it and does
      not sign it, so the hub is trusted; give it an https address.
    - From GitHub: the release's SHA256SUMS. SHA256SUMS.sig cannot be checked
      from PowerShell, so this guards against broken transfers but not
      against a dishonest -GithubMirror, which serves both files. The agent
      checks the signature for its own upgrades.
    A download that does not match is never used, and no other source is
    tried after a mismatch. Certificates are always validated, and a
    redirect from https to http is refused.

    Tokens: -Token and -EnrollToken typed at the prompt end up in the
    PowerShell history file (PSReadLine) and, where script block logging is
    enabled, in the event log. To keep a token out of both, put it in the
    environment and leave the parameter out:
        $env:OVP_TOKEN = Read-Host -Prompt 'device token'
    The script hands the token to "ovp-agent install" in the OVP_TOKEN or
    OVP_ENROLL_TOKEN environment variable, not on its command line: command
    lines are recorded by process-creation auditing (event 4688), Sysmon and
    similar tools, and can be read with less access to a process than its
    environment. Once it has run the agent, the script removes both
    variables from the session. "ovp-agent install" saves the token in the
    agent's configuration file.
.PARAMETER Hub
    Hub address, e.g. https://mon.example.com. Defaults to the hub that
    served this script.
.PARAMETER Token
    Device token. Defaults to $env:OVP_TOKEN.
.PARAMETER EnrollToken
    Enrollment token (one command for many machines). Defaults to
    $env:OVP_ENROLL_TOKEN.
.PARAMETER Name
    Display name used when the device first registers.
.PARAMETER GithubMirror
    Prefix for GitHub downloads when the hub has no binary.
.PARAMETER NoService
    Put the binary in %ProgramFiles%\OmniViewPlus\agent without registering
    the service.
.PARAMETER Uninstall
    Remove the service and the binary.
.PARAMETER DryRun
    Print what would be done without changing anything.
.EXAMPLE
    $env:OVP_TOKEN = Read-Host -Prompt 'device token'; iex (irm https://mon.example.com/install.ps1)
.EXAMPLE
    & ([scriptblock]::Create((Invoke-WebRequest -UseBasicParsing https://mon.example.com/install.ps1).Content)) -Hub https://mon.example.com -Token <token>
.LINK
    https://github.com/tsix2019/omniviewplus
#>
[CmdletBinding()]
param(
    [string]$Hub = '',
    [string]$Token = '',
    [string]$EnrollToken = '',
    [string]$Name = '',
    [string]$GithubMirror = '',
    [switch]$NoService,
    [switch]$Uninstall,
    [switch]$DryRun
)

# The body runs in a child scope, so that run through Invoke-Expression the
# script leaves its preferences and variables out of the caller's session.
# It ends with "return", never "exit", which would close the caller's
# window; errors are thrown (exit code 1 under -File).
& {
    Set-StrictMode -Version Latest
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'

    # Windows PowerShell 5.1 (.NET Framework) may offer only TLS 1.0 and 1.1;
    # add TLS 1.2. SystemDefault (0) leaves the choice to Windows, which offers
    # TLS 1.2 and later, and is kept as it is: adding a flag to it would pin
    # TLS 1.2. PowerShell 7 does not use this setting. Certificate validation
    # is never turned off.
    if ([int][Net.ServicePointManager]::SecurityProtocol -ne 0) {
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    }

    # Filled in by the hub when it serves this script (the hub only fills in an
    # address made of URL-safe ASCII characters); empty when run from a plain copy.
    $HubDefault = '@@HUB_URL@@'
    if ($HubDefault.StartsWith('@@')) { $HubDefault = '' }

    $Repo = 'tsix2019/omniviewplus'
    $ServiceName = 'OmniViewPlusAgent'
    # Bound for SHA256SUMS files, as in the agent's own downloads.
    $MaxSumsBytes = 1MB

    # Taken from the environment unless -Token or -EnrollToken is given.
    if (-not $Token -and $env:OVP_TOKEN) { $Token = $env:OVP_TOKEN }
    if (-not $EnrollToken -and $env:OVP_ENROLL_TOKEN) { $EnrollToken = $env:OVP_ENROLL_TOKEN }

    # Where -NoService puts the binary and where -Uninstall looks for it. When
    # a service is registered, "ovp-agent install" copies itself into place
    # instead. ProgramW6432 is the 64-bit Program Files folder even in a
    # 32-bit PowerShell, and is where the agent installs itself.
    if ($env:OVP_INSTALL_DIR) {
        $InstallDir = $env:OVP_INSTALL_DIR
        if (-not [IO.Path]::IsPathRooted($InstallDir)) { throw 'OVP_INSTALL_DIR must be an absolute path' }
    } else {
        $programFiles = $env:ProgramW6432
        if (-not $programFiles) { $programFiles = $env:ProgramFiles }
        if (-not $programFiles) { $programFiles = 'C:\Program Files' }
        $InstallDir = Join-Path $programFiles 'OmniViewPlus\agent'
    }
    $Bin = Join-Path $InstallDir 'ovp-agent.exe'

    function Write-Log([string]$Message) {
        Write-Host "ovp-install: $Message"
    }

    function Get-Arch {
        # A 32-bit PowerShell on 64-bit Windows reports x86 here and the real
        # architecture in PROCESSOR_ARCHITEW6432.
        $machine = $env:PROCESSOR_ARCHITEW6432
        if (-not $machine) { $machine = $env:PROCESSOR_ARCHITECTURE }
        switch ($machine) {
            'AMD64' { return 'amd64' }
            'ARM64' { return 'arm64' }
            default { throw "unsupported architecture: $machine" }
        }
    }

    function Test-Admin {
        $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
        $principal = New-Object Security.Principal.WindowsPrincipal($identity)
        return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
    }

    # Assert-Admin throws unless the script runs elevated. OVP_INSTALL_DIR
    # (meant for tests) lifts the requirement.
    function Assert-Admin {
        if (-not $env:OVP_INSTALL_DIR -and -not (Test-Admin)) {
            throw 'please run this script from an elevated (Administrator) PowerShell'
        }
    }

    # Write-InstallDirWarning runs before -NoService and -Uninstall touch InstallDir.
    # An administrator would put, and run, a binary there that anyone who can
    # write to OVP_INSTALL_DIR could replace.
    function Write-InstallDirWarning {
        if ($env:OVP_INSTALL_DIR -and (Test-Admin)) {
            Write-Log "warning: OVP_INSTALL_DIR is set; its ACL must not let non-administrators write to $InstallDir, or they can replace ovp-agent.exe"
        }
    }

    # Windows PowerShell 5.1 passes arguments to programs without escaping
    # double quotes, and a trailing backslash escapes the quote it adds around
    # a value with spaces, so such a value could turn into extra arguments.
    function Assert-SafeArgument([string]$What, [string]$Value) {
        if ($Value.Contains('"') -or $Value.EndsWith('\') -or $Value -match '[\x00-\x1f\x7f]') {
            throw "$What must not contain double quotes or control characters, or end in a backslash"
        }
    }

    # Get-FinalUri returns the address a download ended up at after redirects,
    # or $null when the response does not tell.
    function Get-FinalUri($Response) {
        if ($null -eq $Response) { return $null }
        $base = $Response.BaseResponse
        if ($base -is [Net.WebResponse]) { return $base.ResponseUri } # Windows PowerShell 5.1
        if ($null -ne $base) {
            $request = $base.PSObject.Properties['RequestMessage'] # PowerShell 7
            if ($null -ne $request -and $null -ne $request.Value) { return $request.Value.RequestUri }
        }
        return $null
    }

    # Get-File downloads Url to Dest. A redirect from https to http is
    # refused: PowerShell 7 does not follow one, and on Windows PowerShell 5.1
    # the final address is checked and the file thrown away. That error is a
    # SecurityException, which the callers do not treat as a missing file.
    function Get-File([string]$Url, [string]$Dest) {
        $response = Invoke-WebRequest -UseBasicParsing -Uri $Url -OutFile $Dest -PassThru
        if ($Url.StartsWith('https://', [StringComparison]::OrdinalIgnoreCase)) {
            $final = Get-FinalUri $response
            if (($null -eq $final -and $PSVersionTable.PSEdition -eq 'Desktop') -or ($null -ne $final -and $final.Scheme -ne 'https')) {
                Remove-Item -LiteralPath $Dest -Force -ErrorAction SilentlyContinue
                throw (New-Object Security.SecurityException("refusing the download of ${Url}: it was redirected to $final, which is not https"))
            }
        }
    }

    # Select-SumEntry returns the file name and hash of the newest
    # "ovp-agent_<version><Suffix>" listed in a SHA256SUMS file, or $null.
    # Only well-formed lines count: 64 lower-case hex digits, two spaces and a
    # name of [A-Za-z0-9._+-] without ".." and without "_" in the version,
    # compared with letter case and with nothing after it (a CR included). The
    # newest is the last such line (the hub lists versions in ascending order).
    # A name listed more than once is treated as not listed.
    function Select-SumEntry([string]$SumsPath, [string]$Suffix) {
        if ((Get-Item -LiteralPath $SumsPath).Length -gt $MaxSumsBytes) { return $null }
        $lines = [IO.File]::ReadAllText($SumsPath).Split([char]"`n")
        $pattern = '\A[0-9a-f]{64}  (ovp-agent_[A-Za-z0-9.+-]+' + [regex]::Escape($Suffix) + ')\z'
        $file = $null
        foreach ($line in $lines) {
            $m = [regex]::Match($line, $pattern)
            if ($m.Success -and -not $m.Groups[1].Value.Contains('..')) { $file = $m.Groups[1].Value }
        }
        if ($null -eq $file) { return $null }
        $found = @($lines | Where-Object { $_.Length -gt 66 -and $_.Substring(64, 2) -eq '  ' -and $_.Substring(66) -ceq $file })
        if ($found.Count -ne 1) { return $null }
        $hash = $found[0].Substring(0, 64)
        if ($hash -cnotmatch '\A[0-9a-f]{64}\z') { return $null }
        return [pscustomobject]@{ Hash = $hash; File = $file }
    }

    # Assert-Hash throws unless the SHA-256 of Path is Want.
    function Assert-Hash([string]$Path, [string]$Want) {
        if ($Want -cnotmatch '\A[0-9a-f]{64}\z') { throw "invalid checksum for $(Split-Path -Leaf $Path)" }
        $got = (Get-FileHash -Algorithm SHA256 -LiteralPath $Path).Hash.ToLowerInvariant()
        if ($got -cne $Want) {
            throw "SHA-256 mismatch for $(Split-Path -Leaf $Path): want $Want, got $got"
        }
    }

    # Assert-WindowsExecutable throws unless Path starts with "MZ", the start
    # of every Windows executable. Nothing else is ever run.
    function Assert-WindowsExecutable([string]$Path) {
        $head = New-Object byte[] 2
        $stream = [IO.File]::OpenRead($Path)
        try { $n = $stream.Read($head, 0, 2) } finally { $stream.Dispose() }
        if ($n -ne 2 -or $head[0] -ne 0x4D -or $head[1] -ne 0x5A) {
            throw 'the downloaded ovp-agent.exe is not a Windows executable'
        }
    }

    function Clear-AgentToken {
        [Environment]::SetEnvironmentVariable('OVP_TOKEN', $null)
        [Environment]::SetEnvironmentVariable('OVP_ENROLL_TOKEN', $null)
    }

    # Invoke-Agent runs Exe with Arguments, each passed as a separate argument,
    # and returns its exit code. The tokens go through OVP_TOKEN and
    # OVP_ENROLL_TOKEN, set for this one command only (unset when empty);
    # afterwards both are removed from the session.
    function Invoke-Agent([string]$Exe, [string[]]$Arguments, [string]$DeviceToken = '', [string]$EnrollmentToken = '', [switch]$Quiet) {
        # Output the agent writes to stderr is not an error of this script.
        $ErrorActionPreference = 'Continue'
        try {
            Clear-AgentToken
            if ($DeviceToken) { [Environment]::SetEnvironmentVariable('OVP_TOKEN', $DeviceToken) }
            if ($EnrollmentToken) { [Environment]::SetEnvironmentVariable('OVP_ENROLL_TOKEN', $EnrollmentToken) }
            if ($Quiet) {
                & $Exe @Arguments 2>$null | Out-Null
            } else {
                & $Exe @Arguments | Out-Host
            }
            return $LASTEXITCODE
        } finally {
            Clear-AgentToken
        }
    }

    # Get-FromHub fetches the newest agent for Arch from the hub into
    # Tmp\ovp-agent.exe. It returns $false when the hub cannot provide one and
    # throws when a download does not verify.
    #
    # The hub's /dl/SHA256SUMS is generated by the hub and not signed: it
    # guards against broken transfers, and the hub itself is trusted (use an
    # https address).
    function Get-FromHub([string]$Tmp, [string]$Arch) {
        $sums = Join-Path $Tmp 'hub.sums'
        try { Get-File "$Hub/dl/SHA256SUMS" $sums } catch [Security.SecurityException] { throw } catch { return $false }
        $entry = Select-SumEntry $sums ('_windows_' + $Arch + '.exe')
        if ($null -eq $entry) { return $false }
        $dest = Join-Path $Tmp 'ovp-agent.exe'
        try {
            Get-File "$Hub/dl/$($entry.File)" $dest
        } catch [Security.SecurityException] {
            throw
        } catch {
            Remove-Item -LiteralPath $dest -Force -ErrorAction SilentlyContinue
            return $false
        }
        Assert-Hash $dest $entry.Hash
        Write-Log "downloaded $($entry.File) from $Hub"
        return $true
    }

    # Get-FromGitHub fetches the newest release archive for Arch, verifies it
    # and unpacks ovp-agent.exe into Tmp. It returns $false when the release
    # has no such archive and throws when the archive does not verify.
    #
    # The archive is checked against the release's SHA256SUMS. SHA256SUMS.sig
    # cannot be checked from PowerShell, so this guards against broken
    # transfers but not against a dishonest GitHub mirror, which serves both
    # files; the agent's own upgrades check the signature.
    function Get-FromGitHub([string]$Tmp, [string]$Arch, [string]$Base) {
        $sums = Join-Path $Tmp 'gh.sums'
        try { Get-File "$Base/SHA256SUMS" $sums } catch [Security.SecurityException] { throw } catch { return $false }
        $entry = Select-SumEntry $sums ('_windows_' + $Arch + '.zip')
        if ($null -eq $entry) { return $false }
        $zip = Join-Path $Tmp $entry.File
        try { Get-File "$Base/$($entry.File)" $zip } catch [Security.SecurityException] { throw } catch { return $false }
        Assert-Hash $zip $entry.Hash
        Expand-Agent $zip (Join-Path $Tmp 'ovp-agent.exe')
        Write-Log "downloaded $($entry.File) from GitHub Releases"
        return $true
    }

    # Expand-Agent writes the archive member named exactly ovp-agent.exe to
    # Dest, which must not exist yet. Nothing else is unpacked.
    function Expand-Agent([string]$Zip, [string]$Dest) {
        Add-Type -AssemblyName System.IO.Compression
        $stream = [IO.File]::OpenRead($Zip)
        try {
            $archive = New-Object IO.Compression.ZipArchive($stream, [IO.Compression.ZipArchiveMode]::Read)
            try {
                $members = @($archive.Entries | Where-Object { $_.FullName -ceq 'ovp-agent.exe' })
                if ($members.Count -ne 1) { throw "$(Split-Path -Leaf $Zip) does not contain ovp-agent.exe" }
                $in = $members[0].Open()
                try {
                    $out = New-Object IO.FileStream($Dest, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write)
                    try { $in.CopyTo($out) } finally { $out.Dispose() }
                } finally { $in.Dispose() }
            } finally { $archive.Dispose() }
        } finally { $stream.Dispose() }
    }

    # Test-Present reports whether anything, a directory or a link included,
    # exists at Path; Assert-PlainFile throws when that is not a plain file.
    function Test-Present([string]$Path) {
        return [int](New-Object IO.FileInfo($Path)).Attributes -ne -1
    }

    function Assert-PlainFile([string]$Path) {
        $attributes = (New-Object IO.FileInfo($Path)).Attributes
        $special = [int]([IO.FileAttributes]::Directory -bor [IO.FileAttributes]::ReparsePoint)
        if ([int]$attributes -ne -1 -and ([int]$attributes -band $special) -ne 0) {
            throw "$Path is not a regular file; remove it and run this again"
        }
    }

    $Arch = Get-Arch
    if (-not $Hub) { $Hub = $HubDefault }
    $Hub = $Hub.TrimEnd('/')
    $GithubMirror = $GithubMirror.TrimEnd('/')
    Write-Log "system: windows/$Arch"

    if ($Uninstall) {
        if ($DryRun) {
            Write-Log "[dry-run] $Bin uninstall"
            Write-Log "[dry-run] remove $Bin and its leftovers"
            return
        }
        Assert-Admin
        Write-InstallDirWarning
        if (Test-Path -LiteralPath $Bin -PathType Leaf) {
            $code = Invoke-Agent $Bin @('uninstall')
            if ($code -ne 0) { Write-Log 'removing the service reported an error; continuing' }
        }
        # Only the agent's own files are removed: the binary, the backup and
        # failed copy of an upgrade and its temporary ovp-agent.exe.*.new files.
        $leftovers = @($Bin, "$Bin.bak", "$Bin.failed")
        if (Test-Path -LiteralPath $InstallDir -PathType Container) {
            $leftovers += @(Get-ChildItem -LiteralPath $InstallDir -Force |
                    Where-Object { $_.Name -clike 'ovp-agent.exe.*.new' } |
                    ForEach-Object { $_.FullName })
        }
        foreach ($f in $leftovers) {
            if ((Test-Present $f) -and ([int](New-Object IO.FileInfo($f)).Attributes -band [int][IO.FileAttributes]::Directory) -eq 0) {
                [IO.File]::Delete($f)
            }
        }
        Write-Log 'ovp-agent removed'
        return
    }

    if (-not $Hub) { throw '-Hub is required' }
    if ($Hub -notmatch '^https?://') { throw '-Hub must start with http:// or https://' }
    Assert-SafeArgument '-Hub' $Hub
    if ($GithubMirror -and $GithubMirror -notmatch '^https?://') { throw '-GithubMirror must start with http:// or https://' }
    Assert-SafeArgument '-GithubMirror' $GithubMirror
    Assert-SafeArgument '-Name' $Name
    if (-not $NoService -and -not $Token -and -not $EnrollToken) {
        throw 'one of -Token or -EnrollToken is required (or set OVP_TOKEN or OVP_ENROLL_TOKEN)'
    }

    $GitHubBase = "https://github.com/$Repo/releases/latest/download"
    if ($GithubMirror) { $GitHubBase = $GithubMirror + '/' + $GitHubBase }

    if ($DryRun) {
        Write-Log "[dry-run] download $Hub/dl/SHA256SUMS and the newest ovp-agent for windows_$Arch"
        Write-Log "[dry-run] if the hub has none: $GitHubBase/"
        Write-Log '[dry-run] verify SHA-256'
        if ($NoService) {
            Write-Log "[dry-run] copy the binary to $Bin, skip service registration (-NoService)"
        } else {
            Write-Log "[dry-run] run the downloaded binary: ovp-agent.exe install --hub $Hub (token not shown), service: $ServiceName"
        }
        return
    }

    Assert-Admin

    # A private directory with an unguessable name; the downloaded binary only
    # ever lives inside it, and it is removed however the script ends.
    $Tmp = Join-Path ([IO.Path]::GetTempPath()) ('ovp-install-' + [Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $Tmp | Out-Null
    try {
        if (-not (Get-FromHub $Tmp $Arch)) {
            Write-Log "the hub has no ovp-agent for windows_$Arch; trying GitHub Releases"
            if (-not (Get-FromGitHub $Tmp $Arch $GitHubBase)) {
                throw "could not download ovp-agent for windows_$Arch"
            }
        }

        $Downloaded = Join-Path $Tmp 'ovp-agent.exe'
        Assert-WindowsExecutable $Downloaded
        $code = Invoke-Agent $Downloaded @('version') -Quiet
        if ($code -ne 0) { throw "the downloaded binary does not run on this system (windows/$Arch)" }

        if ($NoService) {
            Write-InstallDirWarning
            [IO.Directory]::CreateDirectory($InstallDir) | Out-Null
            Assert-PlainFile $Bin
            [IO.File]::Copy($Downloaded, $Bin, $true)
            Write-Log "installed $Bin; skipping service registration (-NoService)"
        } else {
            # "ovp-agent install" copies the binary to its final location,
            # grants LocalService access to it and registers the service.
            $installArgs = @('install', '--hub', $Hub)
            if ($Name) { $installArgs += @('--name', $Name) }
            if ($GithubMirror) { $installArgs += @('--github-mirror', $GithubMirror) }
            $code = Invoke-Agent $Downloaded $installArgs -DeviceToken $Token -EnrollmentToken $EnrollToken
            if ($code -ne 0) { throw "ovp-agent install failed with exit code $code" }
            Write-Log "ovp-agent is registered as the $ServiceName service and will appear on the hub within 30 seconds"
        }
    } finally {
        Remove-Item -LiteralPath $Tmp -Recurse -Force -ErrorAction SilentlyContinue
    }
}
