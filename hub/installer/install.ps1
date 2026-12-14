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
    tried after a mismatch. Certificates are always validated. Redirects are
    followed one at a time (at most 10): once a download has reached an
    https address, a redirect to anything but https is refused.

    Tokens: -Token and -EnrollToken typed at the prompt end up in the
    PowerShell history file (PSReadLine) and, where script block logging is
    enabled, in the event log. To keep a token out of both, put it in the
    environment and leave the parameter out:
        $env:OVP_TOKEN = Read-Host -Prompt 'device token'
    The script hands the token to "ovp-agent install" in the OVP_TOKEN or
    OVP_ENROLL_TOKEN environment variable, not on its command line: command
    lines are recorded by process-creation auditing (event 4688), Sysmon and
    similar tools, and can be read with less access to a process than its
    environment. Once the agent is installed, the script removes both
    variables from the session; when the install fails, and with -NoService
    or -Uninstall, they are left as they were. "ovp-agent install" saves the
    token in the agent's configuration file.

    Run it as a script block (the examples below), which keeps its parameters
    and settings in a scope of its own. Run through Invoke-Expression (iex),
    the param() block sets $Hub, $Token, $EnrollToken, $Name, $GithubMirror,
    $NoService, $ProbeWrite, $Uninstall and $DryRun in the calling session,
    replacing any variables of the same names.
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
.PARAMETER ProbeWrite
    Let multistep probes send POST, PUT and DELETE requests, request bodies
    and extracted values. -ProbeWrite:$false turns it off again; leaving it
    out keeps the stored choice. Ignored with -NoService (edit config.yaml
    instead).
.PARAMETER Uninstall
    Stop and delete the service and remove the binary. The installed
    binary is not run: the service account may modify its directory. The
    configuration file and the state directory are kept.
.PARAMETER DryRun
    Print what would be done without changing anything.
.NOTES
    Test hooks, for the repository's own tests only; never set them on a
    real install. Each one logs a line when it changes what the script does.
    OVP_INSTALL_DIR        put the binary there and do not require
                           elevation; -Uninstall removes only the agent's
                           files there and leaves the directories
    OVP_TEST_SERVICE_NAME  with OVP_INSTALL_DIR and -Uninstall: the service
                           to remove; without it no service is removed
.EXAMPLE
    $env:OVP_TOKEN = Read-Host -Prompt 'device token'
    & ([scriptblock]::Create((Invoke-WebRequest -UseBasicParsing https://mon.example.com/install.ps1).Content))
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
    [switch]$ProbeWrite,
    [switch]$Uninstall,
    [switch]$DryRun
)

# The body runs in a child scope, so that run through Invoke-Expression the
# script leaves its preferences and variables out of the caller's session.
# It ends with "return", never "exit", which would close the caller's
# window; errors are thrown (exit code 1 under -File).
#
# $PSBoundParameters inside the block is the block's own, so whether
# -ProbeWrite was given at all is handed in as its argument: a switch alone
# cannot tell -ProbeWrite:$false from leaving it out.
& {
    param([bool]$ProbeWriteGiven)
    Set-StrictMode -Version Latest
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'

    # Filled in by the hub when it serves this script (the hub only fills in an
    # address made of URL-safe ASCII characters); empty when run from a plain copy.
    $HubDefault = '@@HUB_URL@@'
    if ($HubDefault.StartsWith('@@')) { $HubDefault = '' }

    $Repo = 'tsix2019/omniviewplus'
    $ServiceName = 'OmniViewPlusAgent'
    # Download bounds, as in the agent's own downloads.
    $MaxSumsBytes = 1MB
    $MaxAgentBytes = 512MB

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

    # Format-Url returns Url without any user name or password in it, for
    # messages.
    function Format-Url([string]$Url) {
        $uri = $null
        if ([Uri]::TryCreate($Url, [UriKind]::Absolute, [ref]$uri) -and $uri.UserInfo) {
            return $uri.Scheme + '://' + $uri.Authority + $uri.PathAndQuery
        }
        return $Url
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
    # (a test hook) lifts the requirement.
    function Assert-Admin {
        if ($env:OVP_INSTALL_DIR) {
            Write-Log "test hook OVP_INSTALL_DIR: using $InstallDir; elevation is not required"
            return
        }
        if (-not (Test-Admin)) {
            throw 'please run this script from an elevated (Administrator) PowerShell'
        }
    }

    # Write-InstallDirWarning runs before -NoService and -Uninstall touch
    # InstallDir. An administrator would put, and run, a binary there that
    # anyone who can write to OVP_INSTALL_DIR could replace.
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

    # Assert-RedirectChain checks the addresses a download has gone through,
    # starting with the one requested. Each must be an absolute http or https
    # address; once one is https, every later one must be too, so that no hop
    # of the chain can leave TLS. More than MaxRedirects redirects are refused.
    # A downgrade is a SecurityException, which the callers do not treat as a
    # missing file.
    function Assert-RedirectChain([Uri[]]$Chain, [int]$MaxRedirects = 10) {
        $secure = $false
        foreach ($uri in $Chain) {
            if (-not $uri.IsAbsoluteUri -or ($uri.Scheme -ne 'http' -and $uri.Scheme -ne 'https')) {
                throw (New-Object Security.SecurityException('refusing a redirect to an address that is not http or https'))
            }
            if ($secure -and $uri.Scheme -ne 'https') {
                throw (New-Object Security.SecurityException('refusing a redirect from https to http'))
            }
            if ($uri.Scheme -eq 'https') { $secure = $true }
        }
        if ($Chain.Count -gt $MaxRedirects + 1) { throw "more than $MaxRedirects redirects" }
    }

    # Copy-Limited copies the stream In to the new file Dest and throws once
    # more than MaxBytes have come.
    function Copy-Limited($In, [string]$Dest, [long]$MaxBytes) {
        $out = New-Object IO.FileStream($Dest, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write)
        try {
            $buffer = New-Object byte[] 65536
            [long]$total = 0
            while (($n = $In.Read($buffer, 0, $buffer.Length)) -gt 0) {
                $total += $n
                if ($total -gt $MaxBytes) {
                    throw (New-Object Security.SecurityException("the download is larger than $MaxBytes bytes"))
                }
                $out.Write($buffer, 0, $n)
            }
        } finally {
            $out.Dispose()
        }
    }

    # Get-File downloads Url to the new file Dest, at most MaxBytes. Redirects
    # are not left to .NET (Windows PowerShell 5.1 follows https to http, and
    # only the final address could be checked afterwards): each one is
    # resolved against the current address and the whole chain is checked by
    # Assert-RedirectChain before the next request. On any failure Dest is
    # removed. Error messages hold no addresses.
    function Get-File([string]$Url, [string]$Dest, [long]$MaxBytes) {
        $chain = New-Object 'Collections.Generic.List[Uri]'
        $chain.Add((New-Object Uri($Url)))
        try {
            while ($true) {
                Assert-RedirectChain $chain.ToArray()
                $uri = $chain[$chain.Count - 1]
                $request = [Net.WebRequest]::Create($uri)
                $request.AllowAutoRedirect = $false
                $request.UserAgent = 'OmniViewPlus'
                try {
                    $response = $request.GetResponse()
                } catch [Net.WebException] {
                    # Error statuses, and on some versions redirects, come as
                    # exceptions that still carry the response.
                    $response = $_.Exception.Response
                    if ($null -eq $response) { throw }
                }
                try {
                    $status = [int]$response.StatusCode
                    if ($status -ge 300 -and $status -lt 400) {
                        $location = $response.Headers['Location']
                        if (-not $location) { throw "HTTP $status without a Location header" }
                        $chain.Add((New-Object Uri($uri, [string]$location)))
                        continue
                    }
                    if ($status -lt 200 -or $status -ge 300) { throw "HTTP $status" }
                    if ($response.ContentLength -gt $MaxBytes) {
                        throw (New-Object Security.SecurityException("the download is larger than $MaxBytes bytes"))
                    }
                    $body = $response.GetResponseStream()
                    try { Copy-Limited $body $Dest $MaxBytes } finally { $body.Dispose() }
                    return
                } finally {
                    $response.Dispose()
                }
            }
        } catch {
            Remove-Item -LiteralPath $Dest -Force -ErrorAction SilentlyContinue
            throw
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

    # Assert-Hash throws unless the SHA-256 of Path is Want. It hashes with
    # .NET rather than Get-FileHash: Get-FileHash is a script function of the
    # Utility module, and Windows PowerShell 5.1 started from PowerShell 7
    # inherits a PSModulePath on which it cannot load it.
    function Assert-Hash([string]$Path, [string]$Want) {
        if ($Want -cnotmatch '\A[0-9a-f]{64}\z') { throw "invalid checksum for $(Split-Path -Leaf $Path)" }
        $sha = [Security.Cryptography.SHA256]::Create()
        $stream = [IO.File]::OpenRead($Path)
        try { $sum = $sha.ComputeHash($stream) } finally { $stream.Dispose(); $sha.Clear() }
        $got = ([BitConverter]::ToString($sum) -replace '-', '').ToLowerInvariant()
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

    # Set-AgentToken sets OVP_TOKEN and OVP_ENROLL_TOKEN in this process; an
    # empty value removes the variable.
    function Set-AgentToken([string]$DeviceToken, [string]$EnrollmentToken) {
        if ($DeviceToken) { $value = $DeviceToken } else { $value = $null }
        [Environment]::SetEnvironmentVariable('OVP_TOKEN', $value)
        if ($EnrollmentToken) { $value = $EnrollmentToken } else { $value = $null }
        [Environment]::SetEnvironmentVariable('OVP_ENROLL_TOKEN', $value)
    }

    # Invoke-Agent runs Exe with Arguments, each passed as a separate argument,
    # and returns its exit code. The tokens go through OVP_TOKEN and
    # OVP_ENROLL_TOKEN, set for this one command only (unset when empty); the
    # values they had before are put back afterwards.
    function Invoke-Agent([string]$Exe, [string[]]$Arguments, [string]$DeviceToken = '', [string]$EnrollmentToken = '', [switch]$Quiet) {
        # Output the agent writes to stderr is not an error of this script.
        $ErrorActionPreference = 'Continue'
        $savedToken = $env:OVP_TOKEN
        $savedEnroll = $env:OVP_ENROLL_TOKEN
        try {
            Set-AgentToken $DeviceToken $EnrollmentToken
            if ($Quiet) {
                & $Exe @Arguments 2>$null | Out-Null
            } else {
                & $Exe @Arguments | Out-Host
            }
            return $LASTEXITCODE
        } finally {
            Set-AgentToken $savedToken $savedEnroll
        }
    }

    # Remove-AgentService stops the service Name, waits for it to stop and
    # deletes it, through the service manager only: the installed binary is
    # never run. A missing service is not an error.
    function Remove-AgentService([string]$Name) {
        $service = Get-Service -Name $Name -ErrorAction SilentlyContinue
        if ($null -eq $service) {
            Write-Log "the $Name service is not installed"
            return
        }
        if ($service.Status -ne [ServiceProcess.ServiceControllerStatus]::Stopped) {
            Stop-Service -Name $Name -Force
            $service.WaitForStatus([ServiceProcess.ServiceControllerStatus]::Stopped, [TimeSpan]::FromSeconds(30))
        }
        # The handle is closed first: while one is open, sc.exe delete only
        # marks the service for deletion, and an immediate reinstall then
        # fails with error 1072.
        $service.Dispose()
        $sc = Join-Path $env:SystemRoot 'System32\sc.exe'
        & $sc delete $Name | Out-Null
        # 1072: already marked for deletion (a handle to it is still open).
        if ($LASTEXITCODE -ne 0 -and $LASTEXITCODE -ne 1072) {
            throw "could not delete the $Name service (sc.exe exit code $LASTEXITCODE)"
        }
        Write-Log "removed the $Name service"
    }

    # Get-FromHub fetches the newest agent for Arch from the hub into
    # Tmp\ovp-agent.exe. It returns $false when the hub cannot provide one and
    # throws when a download does not verify or is refused.
    #
    # The hub's /dl/SHA256SUMS is generated by the hub and not signed: it
    # guards against broken transfers, and the hub itself is trusted (use an
    # https address).
    function Get-FromHub([string]$Tmp, [string]$Arch) {
        $sums = Join-Path $Tmp 'hub.sums'
        try {
            Get-File "$Hub/dl/SHA256SUMS" $sums $MaxSumsBytes
        } catch [Security.SecurityException] {
            throw
        } catch {
            Write-Log "could not download SHA256SUMS from the hub: $($_.Exception.Message)"
            return $false
        }
        $entry = Select-SumEntry $sums ('_windows_' + $Arch + '.exe')
        if ($null -eq $entry) {
            Write-Log "the hub lists no ovp-agent for windows_$Arch"
            return $false
        }
        $dest = Join-Path $Tmp 'ovp-agent.exe'
        try {
            Get-File "$Hub/dl/$($entry.File)" $dest $MaxAgentBytes
        } catch [Security.SecurityException] {
            throw
        } catch {
            Write-Log "could not download $($entry.File) from the hub: $($_.Exception.Message)"
            return $false
        }
        Assert-Hash $dest $entry.Hash
        Write-Log "downloaded $($entry.File) from $(Format-Url $Hub)"
        return $true
    }

    # Get-FromGitHub fetches the newest release archive for Arch, verifies it
    # and unpacks ovp-agent.exe into Tmp. It returns $false when the release
    # has no such archive and throws when the archive does not verify or a
    # download is refused.
    #
    # The archive is checked against the release's SHA256SUMS. SHA256SUMS.sig
    # cannot be checked from PowerShell, so this guards against broken
    # transfers but not against a dishonest GitHub mirror, which serves both
    # files; the agent's own upgrades check the signature.
    function Get-FromGitHub([string]$Tmp, [string]$Arch, [string]$Base) {
        $sums = Join-Path $Tmp 'gh.sums'
        try {
            Get-File "$Base/SHA256SUMS" $sums $MaxSumsBytes
        } catch [Security.SecurityException] {
            throw
        } catch {
            Write-Log "could not download SHA256SUMS from GitHub: $($_.Exception.Message)"
            return $false
        }
        $entry = Select-SumEntry $sums ('_windows_' + $Arch + '.zip')
        if ($null -eq $entry) {
            Write-Log "the release lists no ovp-agent for windows_$Arch"
            return $false
        }
        $zip = Join-Path $Tmp $entry.File
        try {
            Get-File "$Base/$($entry.File)" $zip $MaxAgentBytes
        } catch [Security.SecurityException] {
            throw
        } catch {
            Write-Log "could not download $($entry.File) from GitHub: $($_.Exception.Message)"
            return $false
        }
        Assert-Hash $zip $entry.Hash
        Expand-Agent $zip (Join-Path $Tmp 'ovp-agent.exe')
        Write-Log "downloaded $($entry.File) from GitHub Releases"
        return $true
    }

    # Expand-Agent writes the archive member named exactly ovp-agent.exe to
    # Dest, which must not exist yet. Nothing else is unpacked, and the member
    # may not be larger than MaxAgentBytes.
    function Expand-Agent([string]$Zip, [string]$Dest) {
        Add-Type -AssemblyName System.IO.Compression
        $stream = [IO.File]::OpenRead($Zip)
        try {
            $archive = New-Object IO.Compression.ZipArchive($stream, [IO.Compression.ZipArchiveMode]::Read)
            try {
                $members = @($archive.Entries | Where-Object { $_.FullName -ceq 'ovp-agent.exe' })
                if ($members.Count -ne 1) { throw "$(Split-Path -Leaf $Zip) does not contain ovp-agent.exe" }
                if ($members[0].Length -gt $MaxAgentBytes) { throw "ovp-agent.exe in $(Split-Path -Leaf $Zip) is larger than $MaxAgentBytes bytes" }
                $in = $members[0].Open()
                try { Copy-Limited $in $Dest $MaxAgentBytes } finally { $in.Dispose() }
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

    # Windows PowerShell 5.1 (.NET Framework) may offer only TLS 1.0 and 1.1:
    # unless the setting is SystemDefault (0), which leaves the choice to
    # Windows, it is set to TLS 1.2. TLS 1.3 is not added: on Windows builds
    # whose Schannel lacks it, asking for it can break the handshake.
    # PowerShell 7 leaves the setting at SystemDefault.
    #
    # Certificates are always validated. A session may have turned that off
    # with a ServerCertificateValidationCallback (commonly { $true }); it is
    # cleared for the downloads.
    #
    # Both settings belong to the whole process, so they are put back when
    # the script ends.
    $SavedProtocol = [Net.ServicePointManager]::SecurityProtocol
    $SavedCertificateCallback = [Net.ServicePointManager]::ServerCertificateValidationCallback
    try {
        if ([int]$SavedProtocol -ne 0) {
            [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
        }
        if ($null -ne $SavedCertificateCallback) {
            [Net.ServicePointManager]::ServerCertificateValidationCallback = $null
            Write-Log 'warning: this session had replaced certificate validation (ServerCertificateValidationCallback); certificates are validated for this install anyway'
        }

        $Arch = Get-Arch
        if (-not $Hub) { $Hub = $HubDefault }
        $Hub = $Hub.TrimEnd('/')
        $GithubMirror = $GithubMirror.TrimEnd('/')
        Write-Log "system: windows/$Arch"

        if ($Uninstall) {
            if ($DryRun) {
                Write-Log "[dry-run] stop and delete the $ServiceName service (the installed binary is not run)"
                Write-Log "[dry-run] remove $Bin and its leftovers"
                return
            }
            Assert-Admin
            Write-InstallDirWarning
            # The service is removed here, not by running the installed
            # "ovp-agent.exe uninstall": the service account may modify the
            # program directory (for the self-upgrade), so it may have
            # replaced that binary, and this script runs elevated. With
            # OVP_INSTALL_DIR (a test hook) the service name comes from
            # OVP_TEST_SERVICE_NAME and the service step is skipped without it.
            $removeName = $ServiceName
            if ($env:OVP_INSTALL_DIR) {
                $removeName = $env:OVP_TEST_SERVICE_NAME
                if ($removeName) {
                    Write-Log "test hook OVP_TEST_SERVICE_NAME: removing the $removeName service instead of $ServiceName"
                } else {
                    Write-Log "test hook OVP_INSTALL_DIR: the service is left alone"
                }
            }
            if ($removeName) { Remove-AgentService $removeName }
            # Only the agent's own files are removed: the binary, the backup
            # and failed copy of an upgrade, the package manager record of a
            # Scoop or WinGet install (ovp-agent.exe.managed-by), and the
            # temporary files of install (ovp-agent.exe.*.new and
            # .ovp-agent.exe.managed-by-*) and of upgrades (.ovp-agent-upgrade-*).
            $leftovers = @($Bin, "$Bin.bak", "$Bin.failed", "$Bin.managed-by")
            if (Test-Path -LiteralPath $InstallDir -PathType Container) {
                $leftovers += @(Get-ChildItem -LiteralPath $InstallDir -Force |
                        Where-Object { $_.Name -clike 'ovp-agent.exe.*.new' -or $_.Name -clike '.ovp-agent-upgrade-*' -or $_.Name -clike '.ovp-agent.exe.managed-by-*' } |
                        ForEach-Object { $_.FullName })
            }
            foreach ($f in $leftovers) {
                if ((Test-Present $f) -and ([int](New-Object IO.FileInfo($f)).Attributes -band [int][IO.FileAttributes]::Directory) -eq 0) {
                    [IO.File]::Delete($f)
                }
            }
            if (-not $env:OVP_INSTALL_DIR) {
                # Both directories go only when empty, as with "ovp-agent uninstall".
                foreach ($d in @($InstallDir, (Split-Path -Parent $InstallDir))) {
                    if ((Test-Path -LiteralPath $d -PathType Container) -and -not (Get-ChildItem -LiteralPath $d -Force)) {
                        Remove-Item -LiteralPath $d -Force -ErrorAction SilentlyContinue
                    }
                }
            }
            Write-Log 'ovp-agent removed; the configuration file and the state directory were kept'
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
        if ($Hub -match '^http://') {
            Write-Log 'warning: -Hub uses plain http; anyone on the network path can replace what is downloaded, use https'
        }
        if ($GithubMirror -match '^http://') {
            Write-Log 'warning: -GithubMirror uses plain http; anyone on the network path can replace what is downloaded, use https'
        }
        if ($NoService -and $ProbeWriteGiven) {
            Write-Log 'warning: -ProbeWrite has no effect with -NoService; set probe_write in config.yaml'
        }

        $GitHubBase = "https://github.com/$Repo/releases/latest/download"
        if ($GithubMirror) { $GitHubBase = $GithubMirror + '/' + $GitHubBase }

        if ($DryRun) {
            Write-Log "[dry-run] download $(Format-Url $Hub)/dl/SHA256SUMS and the newest ovp-agent for windows_$Arch"
            Write-Log "[dry-run] if the hub has none: $(Format-Url $GitHubBase)/"
            Write-Log '[dry-run] verify SHA-256'
            if ($NoService) {
                Write-Log "[dry-run] copy the binary to $Bin, skip service registration (-NoService)"
            } else {
                Write-Log "[dry-run] run the downloaded binary: ovp-agent.exe install --hub $(Format-Url $Hub) (token not shown), service: $ServiceName"
                if ($ProbeWriteGiven) {
                    if ($ProbeWrite) {
                        Write-Log '[dry-run] let multistep probes send write requests (-ProbeWrite)'
                    } else {
                        Write-Log '[dry-run] limit multistep probes to GET and HEAD (-ProbeWrite:$false)'
                    }
                }
            }
            return
        }

        Assert-Admin

        # A private directory with an unguessable name; the downloaded binary
        # only ever lives inside it, and it is removed however the script ends.
        $Tmp = Join-Path ([IO.Path]::GetTempPath()) ('ovp-install-' + [Guid]::NewGuid().ToString('N'))
        New-Item -ItemType Directory -Path $Tmp | Out-Null
        try {
            if (-not (Get-FromHub $Tmp $Arch)) {
                Write-Log "trying GitHub Releases for ovp-agent for windows_$Arch"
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
                # grants the service's virtual account (NT SERVICE\OmniViewPlusAgent)
                # access to it and registers the service.
                $installArgs = @('install', '--hub', $Hub)
                if ($Name) { $installArgs += @('--name', $Name) }
                if ($GithubMirror) { $installArgs += @('--github-mirror', $GithubMirror) }
                # Left out, the agent keeps the stored probe_write choice.
                if ($ProbeWriteGiven) {
                    if ($ProbeWrite) { $installArgs += '--probe-write' } else { $installArgs += '--probe-write=false' }
                }
                $code = Invoke-Agent $Downloaded $installArgs -DeviceToken $Token -EnrollmentToken $EnrollToken
                if ($code -ne 0) { throw "ovp-agent install failed with exit code $code" }
                # The agent has saved the token; it is not left in the session.
                Set-AgentToken '' ''
                Write-Log "ovp-agent is registered as the $ServiceName service and will appear on the hub within 30 seconds"
            }
        } finally {
            Remove-Item -LiteralPath $Tmp -Recurse -Force -ErrorAction SilentlyContinue
        }
    } finally {
        [Net.ServicePointManager]::SecurityProtocol = $SavedProtocol
        [Net.ServicePointManager]::ServerCertificateValidationCallback = $SavedCertificateCallback
    }
} ($PSBoundParameters.ContainsKey('ProbeWrite'))
