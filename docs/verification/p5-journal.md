# 第 5 期：系统日志（A 部分）的真机验证

系统日志查看（`agent/journal`、`agent/deep` 的 journal 分支、`hub/deep` 的 `GET /api/v1/devices/{id}/logs/journal`、网页「日志」标签页）只在 Go 测试、Vitest 和 Docker 容器里验证过。没有在运行 systemd 的真实主机上跑过完整的链路，也没有在浏览器里对着真实设备看过「日志」标签页。对应第 5 期规格验收标准 1，以及 p5-01 预检 A11、B10、C4、D2、D4。

本机已经验证过的（不必重做）：
- Docker（`debian:stable`，真实的 systemd-journald，第 5 期 Task 3）：`journalctl -n 0` 可用；6000 字节的消息被 journalctl 输出为 `"MESSAGE":null`，转换时按占位文字处理；字段顺序不固定，转换按对象解码。未在 Debian 11 / Ubuntu 20.04 上复查。
- Docker（`golang:1.26`，装上 systemd 257，第 5 期 Task 4 的后续修复）：`journalctl -o json --no-pager -n 0 -f` 被接受并持续跟随（D2）。
- 同一环境里，采集端 `diagnose`：root 且 `OVP_SYSTEM_LOGS=true` 时输出 `system logs: available` 并有 `logs.journal`；不设时输出 `disabled` 且没有该能力；普通用户不在 `systemd-journal` 组时输出缺组的提示且没有该能力，加入该组后恢复为 `available`。
- 关闭流时 journalctl 进程被结束；journalctl 以非 0 状态退出时，网页收到 `journalctl: exit status N`，不再表现为空日志。
- 样例（`agent/journal/testdata/journal.ndjson`）是手写的，没有来自真实机器的样例（C4 改为不提交真实机器输出）。

没有在浏览器里运行过「日志」标签页（只有 Vitest 组件测试）。

没有做过的：Debian 11（systemd 247）、Ubuntu 20.04（systemd 245）等较旧的 systemd；加固过的 systemd 单元；真实主机；浏览器；下面第 3 至 5 节的全部内容。

编写时的代码：c3e0fbb（`phase-5`）
编写日期：2026-12-16

> **本清单中没有任何一项是在真实主机或浏览器里做过的。** 由维护者逐项填写：「结果」列写「通过」「不通过」或「未验证」加原因，不要留空。不要把令牌、日志里出现的密钥贴进本文件。版本号写「0.7 及以上」，实际版本由发布流程决定（预检 A11、B9）。

## 1. 准备

| # | 步骤 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 1.1 | 机器 | 一台运行 systemd 的 Linux 主机（物理机或虚拟机，不是容器），记下发行版、`systemctl --version \| head -1`、`getent group systemd-journal` | 有 `systemd-journal` 组 | 未验证 |
| 1.2 | 服务端 | 用本分支构建的服务端，建一个 operator 账号、一个 viewer 账号和一个 `write` 范围的 API 令牌（只作测试，用后撤销） | 三者可用 | 未验证 |
| 1.3 | 采集端 | 用本分支构建的完整版采集端，经安装脚本安装（systemd），不带 `--enable-journal`，不设 `OVP_SYSTEM_LOGS` | 采集端在线 | 未验证 |

## 2. 默认关闭与授权

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 2.1 | 默认关闭 | 在采集端机器上 `ovp-agent diagnose` | `system logs: disabled (set OVP_SYSTEM_LOGS=true to enable)`；`capabilities:` 一行没有 `logs.journal` | 未验证 |
| 2.2 | 网页（关闭时） | 在浏览器里打开设备详情的「日志」标签页 | 显示开启说明（含 `OVP_SYSTEM_LOGS=true` 与 `--enable-journal`），开发者工具里没有对 `/logs/journal` 的请求 | 未验证 |
| 2.3 | 接口（关闭时） | operator 令牌 `curl -N -H "Authorization: Bearer …" <hub>/api/v1/devices/<id>/logs/journal` | `409 capability_missing`，消息提到 `OVP_SYSTEM_LOGS` | 未验证 |
| 2.4 | 只开设置、没有组 | 配置里设 `system_logs: true`（不带 `--enable-journal`），重启采集端，`ovp-agent diagnose` | `system logs: the agent user may not read the system journal (it needs the systemd-journal group: …)`，没有 `logs.journal` | 未验证 |
| 2.5 | 授予组 | 重新运行安装脚本并带 `--enable-journal`；`systemctl cat ovp-agent`；以服务用户检查 `id ovp-agent` | 单元里 `SupplementaryGroups=` 含 `systemd-journal`；用户的组里有它；`diagnose` 为 `system logs: available`，能力含 `logs.journal` | 未验证 |
| 2.6 | 收回 | 带 `--disable-journal` 重新安装，再带 `--enable-journal=false` 试一次 | 单元里没有该组；`diagnose` 又给出缺组提示；配置文件里没有 `enable_journal` 行 | 未验证 |

## 3. 实时查看

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 3.1 | 2 秒内出现 | 打开「日志」标签页，在机器上执行 `logger -t ovp-test "hello $(date +%s)"` | 该条在 2 秒内出现（验收标准 1）；记录实际延迟：____ 秒 | 未验证 |
| 3.2 | 单元和级别 | 选 `ssh.service`（或机器上存在的任一服务）和级别 `warning` | 重新加载，只出现该单元、`warning` 及更严重的日志；`logger -p user.info` 的消息不出现 | 未验证 |
| 3.3 | 单元名检查 | 单元框输入 `-f` 回车；再试 `curl -N … '/logs/journal?unit=-f'` 与 `?unit=a%3Bid` | 界面提示不是合法单元名，不发请求；接口都是 `400 bad_request`；机器上 `ps -ef \| grep journalctl` 没有带这些参数的进程 | 未验证 |
| 3.4 | 初始条数 | 分别选 100、500、1000 | 先显示相应数量的已有日志，然后跟随新日志；`tail=1001` 的接口请求为 `400` | 未验证 |
| 3.5 | 过滤、暂停、下载 | 关键字过滤；暂停再继续；下载 | 过滤只影响显示；暂停期间新日志不显示、继续后一次出现；下载文件每行为 时间、级别、单元、文本，以制表符分隔 | 未验证 |
| 3.6 | 控制字符 | `logger "a$(printf '\033[31m')red$(printf '\033[0m') $(printf '\342\200\256')txt"` | 页面上没有转义序列，也没有方向控制字符造成的倒排 | 未验证 |
| 3.7 | 长行 | `logger "$(head -c 20000 /dev/zero \| tr '\0' x)"` | 页面显示被截断的行（以省略号结尾），流不中断，后续日志仍出现 | 未验证 |
| 3.8 | 关闭后无残留 | 关闭标签页后 5 秒内在机器上 `pgrep -a journalctl` | 没有残留的 journalctl 进程；采集端重启、断线重连后也一样 | 未验证 |
| 3.9 | 流的上限 | 对同一台设备同时开 4 个容器或系统日志流，再开第 5 个 | 第 5 个得到 `429 too_many_streams`；30 分钟后流结束并有结束原因 | 未验证 |
| 3.10 | 凭据失效 | 打开流后撤销该 API 令牌（或在另一处注销该会话） | 流在约 20 秒内以「凭据不再有效」结束 | 未验证 |
| 3.11 | 权限 | viewer 账号打开「日志」标签页；viewer 令牌和 `read` 令牌请求接口；没有 `Accept: text/event-stream` 的会话请求 | 页面提示需要 operator；令牌 `403 read_only_token`；会话 `403 event_stream_required` | 未验证 |
| 3.12 | 审计 | 查看服务端审计日志 | 每次成功打开有一条 `journal.logs`，详情含 unit、priority、tail、follow；被拒绝的请求没有 | 未验证 |

## 4. 加固单元与旧版 systemd（预检 D2、D4）

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 4.1 | 加固单元下读取 | 在 2.5 之后，用第 3 节的方式读日志；单元本身带 `ProtectSystem=strict`、`NoNewPrivileges`、`RestrictAddressFamilies` 等（`systemctl cat ovp-agent`） | 日志照常出现；`journalctl` 没有因权限、套接字限制而退出。若退出，网页应显示 `journalctl: exit status N`，并且 `systemctl status ovp-agent` 中没有对应的拒绝记录 | 未验证 |
| 4.2 | systemd 257 | `journalctl -o json --no-pager -n 0 -f` 在 Docker（`golang:1.26` + systemd 257，Task 4）里被接受并持续跟随 | 通过 | 已在 Docker 里验证（第 5 期 Task 4），不是真实主机 |
| 4.3 | Debian 11（systemd 247） | 在这台机器上以采集端用户执行 `journalctl -o json --no-pager -n 0 -f`，另开终端 `logger hello` | 只输出新的一行 JSON，不报 `-n 0` 的参数错误。不可用时 `Args` 在 `tail == 0` 时应改为省略 `-n` 并加 `--since now`，同步改 `TestArgs` | 未验证 |
| 4.4 | Ubuntu 20.04（systemd 245） | 同 4.3 | 同 4.3 | 未验证 |
| 4.5 | 大消息 | 在旧版 systemd 上 `logger` 一条超过 4 KB 的消息 | journalctl 输出的 `MESSAGE` 为字节数组或 `null`，页面显示占位文字或正文，不崩溃 | 未验证 |

## 5. 不支持的环境

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 5.1 | 精简版 | 精简版（`ovp_lite`）采集端设 `OVP_SYSTEM_LOGS=true`，`diagnose` | `system logs: not available in this build (needs the full Linux agent)` | 未验证 |
| 5.2 | 非 Linux | macOS 或 Windows 采集端设 `OVP_SYSTEM_LOGS=true`，`diagnose` | 同上，没有 `logs.journal`；网页的「日志」标签页对非 Linux 设备不出现或提示不支持 | 未验证 |
| 5.3 | 软件包与 Docker | 软件包（OpenWrt 等）与 Docker 镜像里的采集端设 `OVP_SYSTEM_LOGS=true`，`diagnose` | 没有读取权限时，软件包给出 `the package decides the agent's rights; see its install page`，Docker 给出 `the container's settings decide the agent's rights`；都没有叫用户重新运行安装脚本 | 未验证 |
| 5.4 | 没有 systemd 的 Linux（OpenRC、procd） | 设 `OVP_SYSTEM_LOGS=true`，`diagnose` | 没有可读的日志时给出原因，不提供 `logs.journal`；`--enable-journal` 只打印一条「只对 systemd 生效」的说明 | 未验证 |

## 6. 浏览器检查

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 6.1 | 标签页 | 在 Chrome 或 Edge 里打开设备详情页的「日志」标签页（中英文各一次） | 标签页只在 Linux 设备上出现；文案完整、没有未翻译的键名 | 未验证 |
| 6.2 | 交互 | 第 3.2 至 3.5 的界面操作，另外切换到别的浏览器标签页再回来 | 页面隐藏约 10 秒后流被关闭，显示出来时重新打开；暂停状态下需要点「重新连接」 | 未验证 |
| 6.3 | 键盘和读屏 | 只用键盘操作整个标签页；用读屏软件听状态行 | 全部控件可达；状态行只播报流的状态，不朗读日志正文 | 未验证 |
| 6.4 | 长时间 | 保持打开 10 分钟，机器上持续写日志（例如循环 `logger`） | 页面不卡顿，缓冲不超过 5000 条；内存没有持续上涨 | 未验证 |
| 6.5 | 断线 | 打开后重启服务端，再重启采集端 | 显示「连接已断开」或相应原因和「重新连接」；点击后恢复 | 未验证 |

结论：<通过 / 未通过及原因>。任何一行不通过：回到对应任务修复，重新验证后再填写。
