# 第 4 期：手机 App 的真机与模拟器检查

手机 App（`mobile/`）只在以下环境中验证过：Jest（React Native Testing Library，相机、路由与原生模块都是替身）、TypeScript 类型检查、ESLint 和 `expo prebuild`。它没有在任何安卓模拟器、真机或 iOS 模拟器上运行过（用户决定 2：暂不做原生构建；本机没有 Android SDK、模拟器和 Mac）。

本清单列出只有在真实运行时里才能确认的项，来自 p4-02 计划各任务中需要模拟器或真机的步骤。后续任务继续往里追加。

本机已经验证过的（不必重做）：
- 根布局在偏好与服务端列表读完之前不画任何东西，读完后才按保存的主题和语言渲染。存储的值读不出、不是合法 JSON、形状不对或迁移失败时，按默认值启动，不会一直白屏。
- 启动页按服务端状态跳到 `/overview` 或 `/connect`。
- 添加服务端首页、手动输入、配对确认和扫码四个页面的行为，包括：
  - 明文 http 的确认；
  - 配对码与必填项的检查；
  - 两步验证；
  - 429 时显示剩余分钟，并在 `Retry-After` 内禁用该方式的提交（登录被锁不影响配对码）；
  - 重新配对时旧会话吊销失败的提示（`revoke.outcome` 为 `failed`，包括 `error` 为 `null` 的情况）。
- 扫码后只进入确认页。确认页经 `connectWithScan` 发送密钥 `k`，界面上不出现密钥，扫码过程不写日志。
- 每次到达的配对请求（新的扫码或链接，哪怕内容相同）都重新开始确认：不沿用之前的「我已了解风险」勾选、错误或吊销提示。配对成功后，确认页把配对码和密钥从自己的路由参数里清掉。
- 相机权限：
  - 首次使用时直接弹出系统请求，请求期间不显示拒绝说明；
  - 拒绝后可以再请求；永久拒绝后可以打开系统设置；
  - 每次回到 App 都重新读取权限。

以上都只在替身上验证过。

编写时的代码：p4-02 Task 14–15（`phase-4`，78475a8 起；修正轮 1 至 2fdc2b8）

编写日期：2026-12-13

> **本清单中没有任何一项做过。** 由用户逐项填写：「结果」列写「通过」「不通过」或「未验证」，不通过时写看到的现象；不做的行写「未验证」和原因，不要留空。
>
> 不要把手机令牌、配对链接（`ovp://pair?…`）或其中的 `k=` 密钥贴进本文件；截图里也要遮住二维码。第 5 节会锁定一个账户 15 分钟，放到最后做。

## 1. 准备

下面的命令都在仓库根目录的 Git Bash 里运行。

| # | 步骤 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 1.1 | 安卓环境 | 二选一：<br>- 装 Android Studio（Android SDK 与一个 API 34 或 35 的模拟器，需要 Windows 的虚拟化平台/WHPX）；<br>- 准备一台打开了 USB 调试的安卓手机。 | `adb devices` 列出模拟器或手机 | 未验证 |
| 1.2 | 开发构建 | 在 `mobile/` 下：<br>1. `pnpm install --frozen-lockfile`；<br>2. `EXPO_NO_TELEMETRY=1 pnpm android`（即 `expo run:android`，首次会先 prebuild 再用 Gradle 构建）。<br>生成的 `android/` 不要提交。本步骤只用 RN 模板自带的调试密钥库，不要生成任何发布签名密钥 | App 装好后自动打开并连上 Metro | 未验证 |
| 1.3 | 带网页面板的开发服务端 | 1. `export PATH="/c/Program Files/Go/bin:$HOME/go/bin:$PATH"`；<br>2. `sh scripts/embed-web.sh` 构建网页面板，并复制到 `hub/webui/dist`（该目录已被忽略，不会提交）；<br>3. 在仓库外建临时目录 `DEV=$(mktemp -d)`；<br>4. 不带 `-tags nowebui` 启动：`go run ./hub/cmd/ovp-hub serve --listen 0.0.0.0:4399 --data-dir "$DEV/data" --public-url http://10.0.2.2:4399`。真机把 `--public-url` 换成电脑的局域网地址，例如 `http://192.168.1.20:4399`。二维码和配对链接里的 `u` 就是这个地址。 | 浏览器打开 `http://localhost:4399` 是完整的网页面板，不是占位页 | 未验证 |
| 1.4 | 管理员与测试用户 | 1. 初始化码在 `$DEV/data/setup-code`。在浏览器里按面板提示用它建管理员 `admin`，密码自定（下文记作 `<密码>`）。<br>2. 在面板「用户」里再建一个管理员 `locktest`，留给第 5 节锁定用。 | 两个账户都能在网页登录 | 未验证 |
| 1.5 | 取一条配对链接（第 3.12 行和第 4 节用） | 先用 curl 登录。命令前加一个空格，并先 `export HISTCONTROL=ignorespace`，密码就不进 Shell 历史：<br>` curl -s -c "$DEV/cookies" -H 'Content-Type: application/json' -H 'Origin: http://localhost:4399' -d '{"username":"admin","password":"<密码>"}' http://localhost:4399/api/v1/auth/login`<br>每次需要新链接时运行下面这行，链接只放在变量 `QR` 里，不显示也不进历史：<br>`QR=$(curl -s -b "$DEV/cookies" -X POST -H 'Content-Type: application/json' -H 'Origin: http://localhost:4399' -d '{}' http://localhost:4399/api/v1/mobile/pair/start \| node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>process.stdout.write(JSON.parse(s).qr))')` | `echo "${QR:0:12}"` 输出 `ovp://pair?u`。链接 5 分钟内有效，只能用一次；再取一次会作废上一条 | 未验证 |
| 1.6 | 发送深链 | 安卓：`adb shell "am start -a android.intent.action.VIEW -d '$QR'"`。<br>- 外层双引号由本机 Shell 展开 `$QR`；<br>- 内层单引号让手机上的 Shell 把整条链接当作一个参数，`&` 不会被当成分隔符。<br>iOS 模拟器（需要 Mac）：`xcrun simctl openurl booted "$QR"` | 手机收到完整链接；参数被截断时 App 会显示「Invalid pairing link」 | 未验证 |
| 1.7 | iOS（需要 Mac） | 有 Mac 时运行 `EXPO_NO_TELEMETRY=1 pnpm ios`，在 iOS 模拟器上重复第 2–4 节。不需要 Apple 开发者账号 | 与安卓相同 | 未验证（无 Mac） |
| 1.8 | 收尾 | 全部做完后：<br>1. 停掉服务端和第 3.15 行的代理；<br>2. `rm -rf "$DEV"`；<br>3. `unset QR`。 | 仓库里没有新文件（`git status` 干净） | 未验证 |

## 2. 启动与添加服务端首页（p4-02 Task 14 Step 10）

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 2.1 | 首页 | 全新安装后打开 App | 显示大标题「OmniViewPlus」、说明文字、「Scan the pairing QR code」与「Enter the address manually」两个按钮，以及单点登录提示。系统语言为中文时显示中文 | 未验证 |
| 2.2 | 启动不闪 | 1. 在任务 16 的设置页选深色，系统设为浅色；<br>2. 彻底关闭 App 再打开；<br>3. 反过来再试一次。 | 从第一帧起就是所选主题，没有先闪一下另一种主题；状态栏文字颜色与主题相反 | 未验证 |
| 2.3 | 启动不卡 | 冷启动十次 | 每次都在 1 秒内出现首页。根布局在存储读完前不画任何东西，这一行就是确认不会一直白屏。日志里没有「Attempted to navigate before mounting the Root Layout」 | 未验证 |
| 2.4 | 未建页面 | 在任务 16 之前完成一次配对，看跳转后的 `/overview` | 显示 Expo Router 的「Unmatched Route」页面，这是预期的；任务 16 之后改为标签页 | 未验证 |

## 3. 扫码、手动输入与配对确认（p4-02 Task 15 Step 12）

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 3.1 | 明文 http 的确认 | 点「Enter the address manually」，输入 `http://10.0.2.2:4399` | 出现黄色「Unencrypted connection」横幅与勾选行，「Pair」按钮变灰；勾选后可点；改动地址后勾选被清除 | 未验证 |
| 3.2 | 配对码检查 | 配对码填 `1234`，点「Pair」 | 显示「The pairing code has 8 digits.」，没有发出请求 | 未验证 |
| 3.3 | 相机权限的首次请求 | 返回首页，点「Scan the pairing QR code」 | 系统立即弹出相机权限请求；弹窗后面只有占位，没有「Camera access is needed」 | 未验证 |
| 3.4 | 拒绝一次 | 在 3.3 的弹窗里拒绝（安卓上按返回键关掉弹窗也试一次） | 显示「Camera access is needed」、「Allow camera access」和「Enter the address manually」；点「Allow camera access」再次弹出系统请求 | 未验证 |
| 3.5 | 永久拒绝 | 安卓上连续拒绝两次，或选「不再询问」 | 按钮变为「Open system settings」，点后打开本 App 的系统设置页；「Enter the address manually」仍可用 | 未验证 |
| 3.6 | 从设置回来 | 在 3.5 打开的设置页里允许相机，返回 App | 不用离开扫码页，直接显示相机画面 | 未验证 |
| 3.7 | 相机画面 | 允许相机后观察扫码页 | 显示相机画面和底部的玻璃提示条（安卓 12+ 为半透明表面加描边）及「Enter the address manually」；它们不被手势条或 Home 指示条挡住 | 未验证 |
| 3.8 | 使用中撤销权限 | 扫码页打开时，到系统设置里关掉本 App 的相机权限（或用安卓「仅此一次」授权后切到后台再回来），回到 App | 显示「Camera access is needed」，不停在黑屏 | 未验证 |
| 3.9 | 非配对二维码 | 扫一个普通网址的二维码 | 提示条变为「This is not an OmniViewPlus pairing code.」，不跳转；开着 TalkBack/VoiceOver 时会读出这句提示 | 未验证 |
| 3.10 | 配对二维码 | 1. 在浏览器打开 `http://localhost:4399`，进入网页面板「账户 → 手机设备 → 添加手机」显示二维码；<br>2. 用 App 扫描。 | 只跳到「Pair this phone」确认页一次，显示服务端地址（1.3 的 `--public-url`）和 8 位配对码。不显示密钥，也不自动提交。先确认明文 http，再点「Pair」，配对成功（跳转见 2.4）；网页面板的手机设备列表里出现这台手机 | 未验证 |
| 3.11 | 扫码配对不受错码次数影响 | 1. 在网页面板新建一个二维码，记下 8 位码；<br>2. 在手动输入页对这个服务端输错 5 次配对码，使手动输入作废；<br>3. 再扫描同一个二维码并点「Pair」。 | 扫码配对仍然成功（决定 P4-e：带密钥的扫码不计入错码次数） | 未验证 |
| 3.12 | 扫码与深链不写日志 | 做 3.10 和 4.1 的同时运行 `adb logcat -c`，做完后运行 `adb logcat -d \| grep -ci "ovp://pair"`。再在 Shell 里运行 `adb logcat -d \| grep -c "${QR##*k=}"`，按最后一次用过的链接查它的密钥 | 两次计数都是 `0` | 未验证 |
| 3.13 | 两步验证 | 在网页面板给 `admin` 开启 TOTP，然后在手动输入页用密码登录 | 先出现「Two-step verification code」输入框和提示，填对后登录成功 | 未验证 |
| 3.14 | 中文 | 系统语言改为简体中文，重复 3.1、3.4、3.10 | 全部文字为中文，没有英文残留 | 未验证 |
| 3.15 | 重新配对时吊销失败 | 吊销请求要经过一个能单独拦下它的代理，而且两次配对必须用**同一个地址**（App 按地址认出是同一个服务端）。做法：<br>1. 把下面的代码存为 `$DEV/proxy.mjs`；<br>2. `node "$DEV/proxy.mjs"` 启动；<br>3. 在网页面板新建配对码，在 App 的手动输入页用地址 `http://10.0.2.2:4400` 和这个码配对，成功；<br>4. 停掉代理，用 `BLOCK=1 node "$DEV/proxy.mjs"` 重启，此后 `DELETE /api/v1/mobile/self` 返回 502；<br>5. 再新建一个配对码，在 App 里对**同一个** `http://10.0.2.2:4400` 再配对一次。<br>代理代码：<br>`import http from 'node:http'; const block = process.env.BLOCK === '1'; http.createServer((req, res) => { if (block && req.method === 'DELETE' && req.url === '/api/v1/mobile/self') { res.writeHead(502); res.end(); return; } const up = http.request({ host: '127.0.0.1', port: 4399, path: req.url, method: req.method, headers: req.headers }, (r) => { res.writeHead(r.statusCode, r.headers); r.pipe(res); }); up.on('error', () => { res.writeHead(502); res.end(); }); req.pipe(up); }).listen(4400, '0.0.0.0');` | 第二次配对成功后：<br>- 先显示「The previous pairing is still active」和去网页面板吊销旧记录的说明，点「Continue」才离开；<br>- 网页面板的手机设备列表里这台手机有两条；<br>- 手动吊销较早的那条后，App 仍保持登录。 | 未验证 |
| 3.16 | 无障碍 | 打开 TalkBack，走一遍 3.1、3.4、3.10 | 勾选行读作「复选框」并读出选中状态；按钮、输入框都有名称；错误横幅出现时会被朗读；配对码按单个数字读出 | 未验证 |

## 4. 配对链接在其他流程中到达

每行都用 1.5 新取一条链接，再按 1.6 发送。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 4.1 | 冷启动 | 彻底关闭 App（从最近任务里划掉），再发送链接 | App 启动后直接显示「Pair this phone」确认页，带链接里的地址；不出现「Invalid pairing link」或「Unmatched Route」；日志里没有「Attempted to navigate before mounting the Root Layout」。这一行同时检查根布局等存储读完的那段时间 | 未验证 |
| 4.2 | 手动输入页填到一半 | 在手动输入页输入地址和几位配对码，再发送链接 | 打开确认页，显示链接里的地址，不自动提交；按返回键回到手动输入页，刚才填的内容还在 | 未验证 |
| 4.3 | 确认页已在显示另一个服务端 | 1. 发送一条链接，在确认页勾选「I understand, continue without encryption」，不要点「Pair」；<br>2. 再取一条新链接并发送。 | 确认页换成新链接的配对码，勾选被清除，「Pair」按钮变灰。按返回键时，栈里最多只有一个旧确认页；旧页上点「Pair」会提示配对码错误或已过期 | 未验证 |
| 4.4 | 在标签页上 | 任务 16 之后，在已登录的标签页上发送链接 | 确认页盖在标签页上；配对成功后回到标签页，按返回键不会再回到确认页 | 未验证（需任务 16） |
| 4.5 | 成功后的返回栈 | 4.3 里在新确认页点「Pair」并成功后，连续按返回键 | 先回到之前的页面或退出 App；不会回到一个还能配对的旧确认页 | 未验证 |

## 5. 锁定时间（最后做）

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 5.1 | 登录锁定 | 手动输入页选「Use a password」，用 1.4 的 `locktest` 连续输错密码 5 次（`hub/auth/limiter.go`：`LoginMaxFailures = 5`，锁 15 分钟）。<br>模拟器经 `10.0.2.2` 访问时，服务端看到的来源地址和电脑上的浏览器相同，所以锁定期间网页面板也可能登录不了；这就是本节放在最后的原因。 | 第 5 次之后显示「Too many failed sign-in attempts. Try again in 15 minutes.」之类的剩余分钟数，「Sign in」按钮变灰。切到「Use a pairing code」时，这条提示不显示，「Pair」可以点；切回来提示仍在。到时间后「Sign in」恢复 | 未验证 |
