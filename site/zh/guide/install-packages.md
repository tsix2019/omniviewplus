# 包管理器：Homebrew、Scoop、WinGet

采集端 `ovp-agent` 可以从三个包管理器安装：

- 在 Windows 上，由 Scoop 或 WinGet 安装和升级程序，再用 `ovp-agent install` 把它注册为 Windows 服务，与[安装脚本](/zh/guide/install-script#windows-采集端)的做法相同。
- Homebrew 只提供命令行工具。要在 macOS 或 Linux 上把采集端作为服务运行，请使用[安装脚本](/zh/guide/install-script)：它安装一份归 `root` 所有、能自行升级的副本。

只有采集端提供了包。服务端请用 [Docker](/zh/guide/install-docker) 或[直接运行二进制](/zh/guide/install-script#不用-docker-运行服务端)。

## 适用版本

| 包管理器 | 系统 | 包 | 服务 |
|---|---|---|---|
| Homebrew | Apple 芯片和 Intel 的 macOS；`amd64` 和 `arm64` 的 Linux（你的 Homebrew 支持在 Linux 上安装 cask 时） | cask `tsix2019/omniviewplus/ovp-agent` | 不支持，只有命令行工具 |
| Scoop | `amd64` 和 `arm64` 的 Windows 10、11 | bucket `omniviewplus` 中的 `ovp-agent` | 支持，用 `ovp-agent install` |
| WinGet | `amd64` 和 `arm64` 的 Windows 10、11 | `tsix2019.OmniViewPlusAgent`，**暂不可用**（见「已知限制」） | 支持，用 `ovp-agent install` |

- 自 OmniViewPlus v0.5.0 起提供。
- 预发布版本（如 `1.0.0-rc.1`）不会发布到包管理器。

## 安装步骤

你需要服务端地址和面板中的令牌。在**设置 → 设备**中，或点击**新建注册令牌**（一个令牌用于多台机器），或点击**添加设备**，从显示的命令里复制设备令牌。示例从不把令牌写在命令行上（机器上的其他用户能在进程列表中看到命令行），而是把它读入环境变量 `OVP_ENROLL_TOKEN`，`ovp-agent` 读取它的方式与 `--enroll-token` 相同（见[不让令牌出现在进程列表中](/zh/guide/install-script#不让令牌出现在进程列表中)）。用设备令牌时改用 `OVP_TOKEN`，或用 `--token-file` 指向保存令牌的文件。

### Scoop

添加 bucket 需要 Git（`scoop install git`）。如果之后要注册服务，请在**以管理员身份运行**的 PowerShell 窗口中为所有用户安装采集端：

```powershell
scoop bucket add omniviewplus https://github.com/tsix2019/omniviewplus-packages
scoop install --global omniviewplus/ovp-agent
ovp-agent version
```

然后在同一个管理员窗口中注册服务，在提示处输入令牌：

```powershell
$env:OVP_ENROLL_TOKEN = Read-Host -Prompt 'enrollment token'
ovp-agent install --hub https://mon.example.com
Remove-Item Env:OVP_ENROLL_TOKEN
```

为什么要用 `--global`：按用户安装时，程序位于你的用户目录中，你的账户以及以它身份运行的任何程序都能替换这个文件，而以管理员身份运行的 `ovp-agent install` 随后会把它复制到服务的目录里。全局安装把程序放在 `%ProgramData%\scoop` 下，由管理员安装。如果只需要命令行工具，按用户安装 `scoop install omniviewplus/ovp-agent` 即可。

### WinGet

等这个包被 WinGet 社区仓库收录后（见「已知限制」），在管理员 PowerShell 窗口中为整台机器安装：

```powershell
winget install --id tsix2019.OmniViewPlusAgent --scope machine
```

再打开一个新的管理员窗口，让 `ovp-agent` 出现在 `PATH` 中，然后按 Scoop 一节的方法注册服务。使用 `--scope machine` 的理由与 Scoop 的 `--global` 相同。还没有人核实过 WinGet 的整机安装是否落在采集端能识别为 WinGet 的目录中。如果是，有新版本时 `ovp-agent update --check` 会给出 `winget upgrade` 命令。

### `ovp-agent install` 在 Windows 上做了什么

- 把程序复制到 `%ProgramFiles%\OmniViewPlus\agent\ovp-agent.exe`，并注册服务 `OmniViewPlusAgent`，服务以自己的虚拟账户 `NT SERVICE\OmniViewPlusAgent` 运行。配置文件和状态目录在 `%ProgramData%\OmniViewPlus\agent\` 下。
- 在副本旁边写一个小文件 `ovp-agent.exe.managed-by`，记录是哪个包管理器。服务据此知道自己不能替换自身（见「升级」）。
- 服务账户对程序目录只有读取和运行权限，目录中的每个文件都归 Administrators 所有。用 `install.ps1` 安装时，服务账户还可以修改这个目录，这是自升级所需要的；包管理器的安装不会自行升级，所以不给这个权限。

### Homebrew

```sh
brew tap tsix2019/omniviewplus https://github.com/tsix2019/omniviewplus-packages
brew install --cask tsix2019/omniviewplus/ovp-agent
ovp-agent version
```

命令行工具可用于 `ovp-agent version`、`ovp-agent update --check`、`ovp-agent diagnose --config /dev/null`，或者用你自己的状态目录在前台运行采集端：

```sh
read -rs OVP_ENROLL_TOKEN && export OVP_ENROLL_TOKEN; echo
ovp-agent run --hub https://mon.example.com --state-dir "$HOME/.ovp-agent"
```

要把采集端作为服务运行，请使用**添加设备**给出的 Linux 和 macOS 命令，它运行的是[安装脚本](/zh/guide/install-script)。`ovp-agent install` 会拒绝 Homebrew 的副本：它的文件归运行 `brew` 的账户所有，而服务会以 `root` 身份运行它们。Linux 上的 Homebrew 也是如此。不要用 `--force` 绕过这个拒绝。

在 Intel Mac 上，Homebrew 把 `ovp-agent` 链接到 `/usr/local/bin`，而服务自己的副本也放在那里，所以安装脚本会停下并给出提示。请先卸载 cask，再运行安装脚本：

```sh
brew uninstall --cask ovp-agent
```

在 Apple 芯片的 Mac 上，Homebrew 位于 `/opt/homebrew`，cask 与服务可以同时安装。

## 配置

`ovp-agent install` 把启动时给出的设置写入配置文件 `%ProgramData%\OmniViewPlus\agent\config.yaml`，只有管理员和服务能读取它。全部设置见[采集端配置](/zh/reference/agent-config)。编辑文件后，在管理员 PowerShell 窗口中重启服务：

```powershell
Restart-Service OmniViewPlusAgent
```

Homebrew 的命令行工具没有自己的配置。它接受命令行参数和 `OVP_*` 环境变量，默认配置文件存在时也会读取：macOS 上是 `/usr/local/etc/ovp-agent/config.yaml`，Linux 上是 `/etc/ovp-agent/config.yaml`。用安装脚本设置的服务使用[文件的位置](/zh/guide/install-script#文件的位置)中列出的文件。

采集端按以下顺序判断自己是否归包管理器管理：

1. 环境变量 `OVP_INSTALL_TYPE` 设为 `package` 或 `docker`。
2. 在 Windows 上，程序旁边有 `ovp-agent install` 写入的文件 `ovp-agent.exe.managed-by`。
3. 程序所在的目录：Homebrew 的 `Caskroom` 或 `Cellar`，Scoop 的 `scoop\apps`，WinGet 的 `WinGet\Packages` 或 `WinGet\Links`。

都不满足时，就是可以替换自身的普通二进制安装。

## 升级

用包管理器升级：

| 包管理器 | 命令 |
|---|---|
| Homebrew | `brew upgrade --cask ovp-agent` |
| Scoop，全局安装 | 先 `scoop update`，再 `scoop update -g ovp-agent` |
| Scoop，按用户安装 | 先 `scoop update`，再 `scoop update ovp-agent` |
| WinGet | `winget upgrade --id tsix2019.OmniViewPlusAgent` |

这样安装的采集端从不替换自身。面板不为它提供升级；有新版本时，`ovp-agent update`（包括加 `--check` 时）只打印上表中对应包管理器的命令。

在 Windows 上，服务一直运行 `ovp-agent install` 复制的那份副本，直到你再次执行这个命令。每次 `scoop update` 或 `winget upgrade` 之后，请在管理员 PowerShell 窗口中执行：

```powershell
ovp-agent install
```

不带参数时，它沿用配置文件和设备令牌，把新版本复制到位并重启服务。请运行包管理器的 `ovp-agent`（也就是 `PATH` 中的那个），而不是 `%ProgramFiles%\OmniViewPlus\agent\` 中的副本：管理员窗口会拒绝运行后者。

`brew upgrade` 只升级命令行工具。用安装脚本设置的服务与其他脚本安装一样自行升级，见[检查更新](/zh/guide/update-checks)。

## 卸载

在 Windows 上，先在管理员 PowerShell 窗口中删除服务，再卸载包：

```powershell
ovp-agent uninstall
scoop uninstall --global ovp-agent
```

使用 WinGet 时，第二条命令是：

```powershell
winget uninstall --id tsix2019.OmniViewPlusAgent
```

`ovp-agent uninstall` 删除服务、`%ProgramFiles%\OmniViewPlus\agent\` 中的副本及其 `.managed-by` 文件，保留 `%ProgramData%\OmniViewPlus\agent\` 中的配置文件和状态目录。不打算重新安装时，请删除这个目录。

使用 Homebrew 时：

```sh
brew uninstall --cask ovp-agent
brew untap tsix2019/omniviewplus
```

用安装脚本设置的服务用安装脚本删除，见[卸载](/zh/guide/install-script#卸载)。最后在面板中删除这台设备。

## 已知限制

- WinGet：每个版本都会生成清单，但要等维护者提交、并通过微软的审核后，才会进入 WinGet 社区仓库。在此之前 `winget install --id tsix2019.OmniViewPlusAgent` 找不到这个包；请使用 Scoop 或[安装脚本](/zh/guide/install-script#windows-采集端)。
- `scoop update` 或 `winget upgrade` 之后，服务仍运行旧版本，直到你再次执行 `ovp-agent install`（见「升级」）。
- Homebrew 在 macOS 和 Linux 上都只提供命令行工具。在 Intel Mac 上，cask 与用安装脚本设置的服务不能同时安装。
- macOS：程序没有用 Apple 开发者证书签名。cask 安装后会去掉隔离属性，让 macOS 能运行它。未来的 macOS 版本可能不再允许这样做。如果 macOS 提示 `ovp-agent` 已损坏，请改用安装脚本并提交 issue。
- 如果 Scoop 的根目录不叫 `scoop`，采集端无法判断它归 Scoop 管理。此时 `ovp-agent install` 会把服务设置为能自行升级的普通安装，`ovp-agent update` 也可能替换 Scoop 的副本，之后 Scoop 显示的版本就过时了。请使用 Scoop 的默认位置，或者改用 `install.ps1`。
- 当 Scoop 或 WinGet 的安装取代此前用 `install.ps1` 做的安装时，`ovp-agent install` 会收回服务修改程序目录的权限，并把目录中的每个文件交给 Administrators。服务账户自己在目录中某个自有文件上设置的权限（只有服务被攻破时才会这样做）会保留在那个文件上。这样的文件不会被运行，服务也不能再在目录中添加、重命名或删除文件。
- 只有采集端提供了包。

## 验证状态

**未验证。**

测试检查了生成 Homebrew cask、Scoop 清单和 WinGet 清单的 GoReleaser 配置，以及采集端对各包管理器目录的识别。还没有人在真实机器上安装过已发布的包。如果你安装过，欢迎提交 issue，写明操作系统版本、包管理器及其版本和结果。
