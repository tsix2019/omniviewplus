# Package managers: Homebrew, Scoop, WinGet

The agent `ovp-agent` is available from three package managers:

- On Windows, Scoop or WinGet installs and upgrades the program, and `ovp-agent install` then registers it as a Windows service, as the [install script](/guide/install-script#agent-on-windows) does.
- Homebrew provides the command-line tool only. To run the agent as a service on macOS or Linux, use the [install script](/guide/install-script): it installs a copy that belongs to `root` and upgrades itself.

Only the agent is packaged. Run the hub with [Docker](/guide/install-docker) or as a [plain binary](/guide/install-script#hub-without-docker).

## Supported versions

| Package manager | Systems | Package | Service |
|---|---|---|---|
| Homebrew | macOS on Apple silicon and Intel; Linux on `amd64` and `arm64`, where your Homebrew installs casks | cask `tsix2019/omniviewplus/ovp-agent` | No, command-line tool only |
| Scoop | Windows 10 and 11 on `amd64` and `arm64` | `ovp-agent` in the bucket `omniviewplus` | Yes, with `ovp-agent install` |
| WinGet | Windows 10 and 11 on `amd64` and `arm64` | `tsix2019.OmniViewPlusAgent`, **not available yet** (see Known limitations) | Yes, with `ovp-agent install` |

- Available from OmniViewPlus v0.5.0.
- Pre-releases (versions such as `1.0.0-rc.1`) are not published to package managers.

## Install

You need the hub's address and a token from the panel. Under **Settings → Devices** either click **New enrollment token** (one token for many machines) or click **Add device** and copy the device token from the command it shows. The examples never put the token on a command line, where other users of the machine could see it in the process list: they read it into the environment variable `OVP_ENROLL_TOKEN`, which `ovp-agent` reads like `--enroll-token` ([Keeping a token out of the process list](/guide/install-script#keeping-a-token-out-of-the-process-list)). For a device token use `OVP_TOKEN` instead, or `--token-file` with a file that holds it.

### Scoop

Scoop needs Git to add a bucket (`scoop install git`). To register the service later, install the agent for all users, from a PowerShell window opened with **Run as administrator**:

```powershell
scoop bucket add omniviewplus https://github.com/tsix2019/omniviewplus-packages
scoop install --global omniviewplus/ovp-agent
ovp-agent version
```

Then register the service from the same elevated window. Type the token at the prompt:

```powershell
$env:OVP_ENROLL_TOKEN = Read-Host -Prompt 'enrollment token'
ovp-agent install --hub https://mon.example.com
Remove-Item Env:OVP_ENROLL_TOKEN
```

Why `--global`: a per-user install keeps the program in your user profile, where your account, and any program running as it, can replace the file that the elevated `ovp-agent install` then copies into the service's directory. A global install keeps it under `%ProgramData%\scoop`, installed by an administrator. If you only want the command-line tool, a per-user `scoop install omniviewplus/ovp-agent` is fine.

### WinGet

Once the package is listed in the WinGet community repository (see Known limitations), install it for the whole machine from an elevated PowerShell window:

```powershell
winget install --id tsix2019.OmniViewPlusAgent --scope machine
```

Open a new elevated window so that `ovp-agent` is on the `PATH`, then register the service as shown for Scoop. `--scope machine` has the same reason as `--global` for Scoop. Nobody has checked yet that a machine-wide WinGet install lands in a directory the agent recognises as WinGet's. If it does, `ovp-agent update --check` names the `winget upgrade` command once a newer version exists.

### What `ovp-agent install` does on Windows

- It copies the program to `%ProgramFiles%\OmniViewPlus\agent\ovp-agent.exe` and registers the service `OmniViewPlusAgent`, which runs as its own virtual account `NT SERVICE\OmniViewPlusAgent`. The configuration file and the state directory are under `%ProgramData%\OmniViewPlus\agent\`.
- Next to the copy it writes a small file, `ovp-agent.exe.managed-by`, that names the package manager. That is how the service knows that it must not replace itself (see Upgrade).
- The service account may only read and run its program directory, and Administrators own every file in it. After an install with `install.ps1` the service account may also modify that directory, which the self-upgrade needs; a package manager install does not upgrade itself, so it does not get that right.

### Homebrew

```sh
brew tap tsix2019/omniviewplus https://github.com/tsix2019/omniviewplus-packages
brew install --cask tsix2019/omniviewplus/ovp-agent
ovp-agent version
```

The command-line tool is useful for `ovp-agent version`, `ovp-agent update --check`, `ovp-agent diagnose --config /dev/null`, or to run the agent in the foreground with a state directory of your own:

```sh
read -rs OVP_ENROLL_TOKEN && export OVP_ENROLL_TOKEN; echo
ovp-agent run --hub https://mon.example.com --state-dir "$HOME/.ovp-agent"
```

To run the agent as a service, use the command for Linux and macOS that **Add device** shows, which runs the [install script](/guide/install-script). `ovp-agent install` refuses Homebrew's copy: its files belong to the account that runs `brew`, and the service would run them as `root`. This applies to Homebrew on Linux as well. Do not get around the refusal with `--force`.

On an Intel Mac, Homebrew links `ovp-agent` into `/usr/local/bin`, where the service's own copy goes, so the install script stops with a message. Remove the cask first, then run the install script:

```sh
brew uninstall --cask ovp-agent
```

On Apple silicon, Homebrew lives in `/opt/homebrew`, and the cask and the service can be installed side by side.

## Configuration

`ovp-agent install` writes the settings it was started with to the configuration file `%ProgramData%\OmniViewPlus\agent\config.yaml`, which only administrators and the service can read. All settings are described in [Agent configuration](/reference/agent-config). After editing the file, restart the service from an elevated PowerShell window:

```powershell
Restart-Service OmniViewPlusAgent
```

The Homebrew command-line tool has no configuration of its own. It takes flags and `OVP_*` environment variables, and reads the default configuration file if it exists: `/usr/local/etc/ovp-agent/config.yaml` on macOS, `/etc/ovp-agent/config.yaml` on Linux. A service set up with the install script uses the files listed in [Where the files go](/guide/install-script#where-the-files-go).

How the agent knows that a package manager owns it, in this order:

1. The environment variable `OVP_INSTALL_TYPE`, if it is set to `package` or `docker`.
2. On Windows, the file `ovp-agent.exe.managed-by` next to the program, written by `ovp-agent install`.
3. The directory of the program: Homebrew's `Caskroom` or `Cellar`, Scoop's `scoop\apps`, WinGet's `WinGet\Packages` or `WinGet\Links`.

Otherwise it is a plain binary install that may replace itself.

## Upgrade

Upgrade with the package manager:

| Package manager | Command |
|---|---|
| Homebrew | `brew upgrade --cask ovp-agent` |
| Scoop, global install | `scoop update` and then `scoop update -g ovp-agent` |
| Scoop, per-user install | `scoop update` and then `scoop update ovp-agent` |
| WinGet | `winget upgrade --id tsix2019.OmniViewPlusAgent` |

An agent installed this way never replaces itself. The panel offers no upgrade for it, and when a newer version exists, `ovp-agent update` (also with `--check`) only prints the command above for your package manager.

On Windows the service keeps running the copy that `ovp-agent install` made until you run that command again. After every `scoop update` or `winget upgrade`, run it from an elevated PowerShell window:

```powershell
ovp-agent install
```

Without arguments it reuses the configuration file and the device token, copies the new version into place and restarts the service. Run the package manager's `ovp-agent`, which is the one on the `PATH`, not the copy in `%ProgramFiles%\OmniViewPlus\agent\`, which an elevated prompt refuses to run.

`brew upgrade` upgrades only the command-line tool. A service set up with the install script upgrades itself like any script install, see [Update checks](/guide/update-checks).

## Uninstall

On Windows, remove the service first, then the package, from an elevated PowerShell window:

```powershell
ovp-agent uninstall
scoop uninstall --global ovp-agent
```

With WinGet, the second command is:

```powershell
winget uninstall --id tsix2019.OmniViewPlusAgent
```

`ovp-agent uninstall` removes the service and the copy in `%ProgramFiles%\OmniViewPlus\agent\` with the `.managed-by` file, and keeps the configuration file and the state directory in `%ProgramData%\OmniViewPlus\agent\`. Delete that directory if you do not plan to reinstall.

With Homebrew:

```sh
brew uninstall --cask ovp-agent
brew untap tsix2019/omniviewplus
```

A service set up with the install script is removed with the install script, see [Uninstall](/guide/install-script#uninstall). Finally delete the device in the panel.

## Known limitations

- WinGet: the manifests are generated for every release, but they reach the WinGet community repository only after a maintainer submits them and Microsoft's review accepts them. Until then `winget install --id tsix2019.OmniViewPlusAgent` finds nothing; use Scoop or the [install script](/guide/install-script#agent-on-windows).
- After `scoop update` or `winget upgrade` the service runs the old version until you run `ovp-agent install` again (see Upgrade).
- Homebrew provides the command-line tool only, on macOS and on Linux. On an Intel Mac, the cask and a service set up with the install script cannot be installed at the same time.
- macOS: the program is not signed with an Apple developer certificate. The cask removes the quarantine attribute after installing so that macOS runs it. A future macOS version may stop allowing this. If macOS reports that `ovp-agent` is damaged, use the install script and open an issue.
- If your Scoop root directory is not named `scoop`, the agent cannot tell that Scoop owns it. `ovp-agent install` then sets the service up as a plain install that upgrades itself, and `ovp-agent update` may replace Scoop's copy, after which Scoop reports an outdated version. Keep Scoop's default location, or use `install.ps1` instead.
- When a Scoop or WinGet install replaces an earlier `install.ps1` install, `ovp-agent install` takes away the service's right to modify the program directory and gives every file there to Administrators. A permission that the service account itself set on one of its own files there (which only a compromised service would do) stays on that file. Such a file is never run, and the service can no longer add, rename or delete files in the directory.
- Only the agent is packaged.

## Verification status

**Not verified.**

Tests check the GoReleaser configuration that generates the Homebrew cask, the Scoop manifest and the WinGet manifests, and the agent's detection of the package managers' directories. Nobody has installed the published packages on a real machine yet. If you do, please open an issue with your operating system version, the package manager and its version, and the result.
