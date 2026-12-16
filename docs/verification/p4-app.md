# 第 4 期：手机 App 的真机与模拟器检查

手机 App（`mobile/`）只在以下环境中验证过：Jest（React Native Testing Library，相机、路由与原生模块都是替身）、TypeScript 类型检查、ESLint 和 `expo prebuild`。它没有在任何安卓模拟器、真机或 iOS 模拟器上运行过（用户决定 2：暂不做原生构建；本机没有 Android SDK、模拟器和 Mac）。

本清单列出只有在真实运行时里才能确认的项，来自 p4-02 计划各任务中需要模拟器、真机、Gradle 或 Xcode 的步骤（包括 Task 16 Step 9–10）。后续任务继续往里追加。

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
- 标签外壳（Task 16）：
  - 四个标签的顺序、中英文标签名和图标名；
  - 标签栏颜色取自主题，`minimizeBehavior` 为 `onScrollDown`；
  - 当前服务端被移除或被退出时，标签布局立即跳回 `/connect`；
  - 每个标签里的栈只有 `index` 一页，开启原生大标题，标题随语言变化；
  - 四个占位页。p4-03 把四个标签都换成了真正的页面（总览第 13 节、告警第 14 节、需要关注第 19 节、设置第 18 节），p4-03 Task 16 删掉了占位页和它们的文案；总览占位页上的事件数和「Latest alert」一行随之去掉，流里中文的检查改到告警页（6.2）。

以上都只在替身上验证过：原生标签栏、原生栈和实时连接在测试里都是替身。

另外在本机做过的构建与接口检查（不是 App 本身在运行）：
- `expo prebuild --platform android`（`pnpm check:manifest`）通过；`expo export --platform android` 能把含标签页的整个 App 打成 Hermes 包。
- iOS 的 `Info.plist` 这次没有重新生成：Task 16 没有改 `app.config.ts`，沿用 Task 0 在 Linux 容器里的核对结果（见规格 2.1）。
- p4-04 Task 1 起，`pnpm check:manifest` 还核对：App 清单与自动链接的原生库清单里的全部安卓权限都在允许列表里（`SYSTEM_ALERT_WINDOW`、`AD_ID`、存储与媒体读写权限被屏蔽）；三个小组件已注册；`build.gradle` 有发布签名钩子和由 `OVP_VERSION` 算出的 `versionCode`；用 `expo config --type introspect` 核对 iOS 权限声明：默认只有 App Group，设 `OVP_IOS_PUSH=1` 才有 `aps-environment` 和时效通知（决定 P4-r）。Gradle 在构建时从 Maven 依赖合并进来的权限不在其中，见第 21 节。
- 用 curl 对开发服务端（`-tags nowebui`，数据在仓库外的临时目录）检查：
  - 扫码方式配对（`code` 加 `key`）成功，名称「客厅的手机 📱」原样出现在手机设备列表里；同一个码和密钥再用一次返回 `401 invalid_pair_code`；
  - 手机令牌能打开 `/api/v1/stream`：响应类型 `text/event-stream`，先收到 `: ok`，20 秒后收到 `: keep-alive`；
  - 在网页侧吊销这台手机后，已打开的流在下一次保活时正常结束（约 21 秒），再连得到 `401 unauthorized`；
  - 服务端停止时，打开的流立即断开；重启后同一个令牌能重新连上；
  - 服务端日志里没有任何令牌。

编写时的代码：p4-02 Task 14–15（`phase-4`，78475a8 起；修正轮 1 至 2fdc2b8）与 Task 16（d15ef7a、febfa19）；p4-03 各任务在第 11–18 节追加，p4-03 Task 16–17 加了第 19–20 节并按当时的代码核对了全文

编写日期：2026-12-13

> **本清单中没有任何一项做过。** 由用户逐项填写：「结果」列写「通过」「不通过」或「未验证」，不通过时写看到的现象；不做的行写「未验证」和原因，不要留空。
>
> 不要把手机令牌、配对链接（`ovp://pair?…`）或其中的 `k=` 密钥贴进本文件；截图里也要遮住二维码。第 10 节会锁定一个账户 15 分钟，放到最后做。

## 1. 准备

下面的命令都在仓库根目录的 Git Bash 里运行。

| # | 步骤 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 1.1 | 安卓环境 | 二选一：<br>- 装 Android Studio（Android SDK 与一个 API 34 或 35 的模拟器，需要 Windows 的虚拟化平台/WHPX）；<br>- 准备一台打开了 USB 调试的安卓手机。 | `adb devices` 列出模拟器或手机 | 未验证 |
| 1.2 | 开发构建 | 在 `mobile/` 下：<br>1. `pnpm install --frozen-lockfile`；<br>2. `EXPO_NO_TELEMETRY=1 pnpm android`（即 `expo run:android`，首次会先 prebuild 再用 Gradle 构建）。<br>生成的 `android/` 不要提交。本步骤只用 RN 模板自带的调试密钥库，不要生成任何发布签名密钥 | App 装好后自动打开并连上 Metro | 未验证 |
| 1.3 | 带网页面板的开发服务端 | 1. `export PATH="/c/Program Files/Go/bin:$HOME/go/bin:$PATH"`；<br>2. `sh scripts/embed-web.sh` 构建网页面板，并复制到 `hub/webui/dist`（该目录已被忽略，不会提交）；<br>3. 在仓库外建临时目录 `DEV=$(mktemp -d)`；<br>4. 不带 `-tags nowebui` 启动：`go run ./hub/cmd/ovp-hub serve --listen 0.0.0.0:4399 --data-dir "$DEV/data" --public-url http://10.0.2.2:4399`。真机把 `--public-url` 换成电脑的局域网地址，例如 `http://192.168.1.20:4399`。二维码和配对链接里的 `u` 就是这个地址。 | 浏览器打开 `http://localhost:4399` 是完整的网页面板，不是占位页 | 未验证 |
| 1.4 | 管理员与测试用户 | 1. 初始化码在 `$DEV/data/setup-code`。在浏览器里按面板提示用它建管理员 `admin`，密码自定（下文记作 `<密码>`）。<br>2. 在面板「用户」里再建两个账户：<br>- 管理员 `locktest`，留给第 10 节锁定用；<br>- 查看者（viewer）`totptest`，留给 3.13 开两步验证用。这样 `admin` 始终不开两步验证，第 1.5 行的 curl 登录和后面各行用 `admin` 的步骤都不需要验证码。<br>3. 新建的账户第一次在网页登录时必须改密码。分别用 `locktest`、`totptest` 在网页登录一次，把密码改好（下文记作 `<locktest 密码>`、`<totptest 密码>`），再退出，最后用 `admin` 登录回来。 | 三个账户都能在网页登录；`locktest`、`totptest` 不再要求改密码 | 未验证 |
| 1.5 | 取一条配对链接（第 3.12 行和第 4 节用） | 先用 curl 登录。命令前加一个空格，并先 `export HISTCONTROL=ignorespace`，密码就不进 Shell 历史：<br>` curl -s -c "$DEV/cookies" -H 'Content-Type: application/json' -H 'Origin: http://localhost:4399' -d '{"username":"admin","password":"<密码>"}' http://localhost:4399/api/v1/auth/login`<br>每次需要新链接时运行下面这行，链接只放在变量 `QR` 里，不显示也不进历史：<br>`QR=$(curl -s -b "$DEV/cookies" -X POST -H 'Content-Type: application/json' -H 'Origin: http://localhost:4399' -d '{}' http://localhost:4399/api/v1/mobile/pair/start \| node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>process.stdout.write(JSON.parse(s).qr))')` | `echo "${QR:0:12}"` 输出 `ovp://pair?u`。链接 5 分钟内有效，只能用一次；再取一次会作废上一条 | 未验证 |
| 1.6 | 发送深链 | 安卓：`adb shell "am start -a android.intent.action.VIEW -d '$QR'"`。<br>- 外层双引号由本机 Shell 展开 `$QR`；<br>- 内层单引号让手机上的 Shell 把整条链接当作一个参数，`&` 不会被当成分隔符。<br>iOS 模拟器（需要 Mac）：`xcrun simctl openurl booted "$QR"` | 手机收到完整链接；参数被截断时 App 会显示「Invalid pairing link」 | 未验证 |
| 1.7 | iOS（需要 Mac） | 有 Mac 时运行 `EXPO_NO_TELEMETRY=1 pnpm ios`，在 iOS 模拟器上重复第 2–4 节。不需要 Apple 开发者账号 | 与安卓相同 | 未验证（无 Mac） |
| 1.8 | 收尾 | 全部做完后：<br>1. 停掉服务端、第 3.15 行的代理和第 6.1 行的采集端（各自的终端里按 Ctrl+C）；<br>2. `rm -rf "$DEV"`。各行创建的文件都在 `$DEV` 里：服务端数据、Cookie、第 3.15 行的 `proxy.mjs`、第 6.1 行采集端的配置与状态目录（其中有登记后的设备令牌）；<br>3. `unset QR ENR KEY APP_UID`。 | 仓库里没有新文件（`git status` 干净） | 未验证 |

## 2. 启动与添加服务端首页（p4-02 Task 14 Step 10）

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 2.1 | 首页 | 全新安装后打开 App | 显示大标题「OmniViewPlus」、说明文字、「Scan the pairing QR code」与「Enter the address manually」两个按钮，以及单点登录提示。系统语言为中文时显示中文 | 未验证 |
| 2.2 | 启动不闪 | 1. 系统设为浅色，在 App 的 Settings 标签「Appearance」里选「Dark」（中文「外观」→「深色」）；<br>2. 彻底关闭 App 再打开；<br>3. 反过来再试一次：系统设为深色，App 里选「Light」。<br>外观设置由 p4-03 Task 15 提供（第 18 节） | 从第一帧起就是所选主题，没有先闪一下另一种主题；状态栏文字颜色与主题相反 | 未验证 |
| 2.3 | 启动不卡 | 冷启动十次 | 每次都在 1 秒内出现首页。根布局在存储读完前不画任何东西，这一行就是确认不会一直白屏。日志里没有「Attempted to navigate before mounting the Root Layout」 | 未验证 |
| 2.4 | 配对后的页面 | 完成一次配对（3.10） | 进入「Overview」标签页，不出现 Expo Router 的「Unmatched Route」页面。标签页本身的检查见第 5 节 | 未验证 |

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
| 3.12 | 扫码与深链不写日志 | 安卓系统自己的进程（如 `ActivityManager`）会在系统日志里记下收到的深链，那不是本 App 写的，所以只数本 App 的日志行：<br>1. 做 3.10 和 4.1 之前运行 `adb logcat -c`；<br>2. 做完后取本 App 的 UID：`APP_UID=$(adb shell pm list packages -U com.tsix2019.omniviewplus \| sed -E 's/.*uid:([0-9]+).*/\1/' \| tr -d '\r')`；<br>3. `adb logcat -d --uid="$APP_UID" \| grep -c -i -F -- "ovp://pair"`；<br>4. 按最后一次用过的链接查它的密钥：`KEY="${QR##*k=}"; adb logcat -d --uid="$APP_UID" \| grep -c -F -- "$KEY"; unset KEY`。<br>`-F --` 让以 `-` 开头的密钥也当作普通文本查。`--uid` 需要安卓 9 以上；更旧的系统改用 `--pid=$(adb shell pidof -s com.tsix2019.omniviewplus)`，但它只覆盖当前这个进程，查不到 4.1 冷启动之前的进程 | 两次计数都是 `0` | 未验证 |
| 3.13 | 两步验证 | 1. 在网页面板退出 `admin`，用 1.4 的 `totptest` 登录，在「账户」里开启两步验证（TOTP），保存好恢复码，然后退出，再用 `admin` 登录回来；<br>2. 在 App 的手动输入页选「Use a password」，地址 `http://10.0.2.2:4399`，用 `totptest` / `<totptest 密码>` 登录。<br>`admin` 不开两步验证，后面各行照常用 `admin` | 先出现「Two-step verification code」输入框和提示，填对后登录成功。App 对每个地址只保存一条记录，这次登录替换了同一地址上 `admin` 的记录；后面需要以 `admin` 登录的行（如 5.1）会先重新配对 | 未验证 |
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
| 4.4 | 在标签页上 | 在已登录的标签页上发送链接 | 确认页盖在标签页上；配对成功后回到标签页，按返回键不会再回到确认页 | 未验证 |
| 4.5 | 成功后的返回栈 | 4.3 里在新确认页点「Pair」并成功后，连续按返回键 | 先回到之前的页面或退出 App；不会回到一个还能配对的旧确认页 | 未验证 |

## 5. 标签外壳与总览（p4-02 Task 16 Step 9）

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 5.1 | 配对后进入标签页 | 按 1.5、1.6 用 `admin` 的新链接配对：确认明文 http 后点「Pair」 | 底部有四个标签：Overview、Alerts、Attention、Settings。<br>- 安卓是 Material 底部导航，图标依次为 dashboard、notifications、warning、settings；<br>- iOS 是系统标签栏，图标为 SF Symbols，选中的标签图标是实心的。<br>总览页大标题「Overview」；最上面的服务端卡片写着服务端名、「Signed in as admin」和「Connected」（前面是绿色实心点）；下面是四个汇总数字、搜索框、排序和设备列表（总览页的逐项检查见第 13 节）。网页面板的手机设备列表里出现这台手机，名称是手机型号 | 未验证 |
| 5.2 | 各个标签 | 依次点 Alerts、Attention、Settings，再回到 Overview | 每个标签都有自己的原生大标题（Alerts、Attention、Settings）和自己的页面（告警列表、需要关注列表、设置页；告警和设置的逐项检查见第 14、18 节）；切换时不闪白，也不出现「Unmatched Route」。安卓上在别的标签按返回键时的行为记下来（回到 Overview 还是退出 App） | 未验证 |
| 5.3 | 从设置添加服务端 | Settings 标签点「Manage servers」，再点「Add a server」（p4-03 Task 15 起「Add a server」在服务端列表里），然后按返回键 | 添加服务端首页盖在标签页上；返回后回到服务端列表，仍是登录状态 | 未验证 |
| 5.4 | 前后台 | 停在 Overview，按 Home 键，等 10 秒再回到 App | 状态短暂显示「Connecting…」后回到「Connected」（在后台时连接已断开） | 未验证 |
| 5.5 | 冷启动直接连接 | 从最近任务里划掉 App，再从桌面图标打开 | 直接进入 Overview，几秒内服务端卡片上的状态变为「Connected」（读屏读作「Live updates: Connected」，见 9.2），不需要先切到后台再回来。App 刚启动时系统可能还没报告前后台状态，这时也要连接 | 未验证 |
| 5.6 | 地址不写协议 | Settings →「Manage servers」→「Add a server」→「Enter the address manually」，地址填 `10.0.2.2:4399`（不写协议），选「Use a password」，填 `admin` / `<密码>`，点「Sign in」；然后把地址改成 `http://10.0.2.2:4399`，勾选明文警告后再点「Sign in」 | 第一次：不写协议时按 https 连接，显示红色横幅「Cannot reach the server. Check the address and your network. If the server does not use HTTPS, enter the full address starting with http://.」。第二次：登录成功并回到 Overview。同一地址的记录被替换，不会出现两条（Settings →「Manage servers」里这个地址只有一行）；网页面板的手机设备列表里多一台本次登录的手机，旧的那条已被 App 吊销 | 未验证 |

## 6. 实时推送（SSE）

先让一台采集端在线，并造一条名字含中文和表情的告警。总览页订阅 `overview` 和 `alerts` 两个主题，只用它们更新数字：`overview` 事件只带设备 ID 和数字，告警事件只让总览重新读一次数字，总览上不显示告警标题。流里的中文要在告警页上看：告警页把 `alert.fired` 事件里的告警直接放进进行中列表（需要 p4-03 Task 11）。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 6.1 | 准备采集端和中文告警 | 下面 1、2 步都在一个新的 Git Bash 终端里做（采集端要一直开着）：先 `cd` 到仓库根目录，`export PATH="/c/Program Files/Go/bin:$HOME/go/bin:$PATH"`，再把 `DEV` 设成 1.3 里的同一个目录（在原终端里 `echo "$DEV"` 查看，然后 `DEV=<那个目录>`）。<br>1. 建注册令牌，只放在变量里：<br>`ENR=$(curl -s -b "$DEV/cookies" -X POST -H 'Content-Type: application/json' -H 'Origin: http://localhost:4399' -d '{"name":"phone-test"}' http://localhost:4399/api/v1/enroll-tokens \| node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>process.stdout.write(JSON.parse(s).token))')`<br>2. 写一个只给这次用的采集端配置，并在这个终端里前台运行采集端。配置文件和状态目录都用明确的路径，不会读到或写进本机已安装的采集端：<br>`mkdir -p "$DEV/agent" && printf 'hub: http://localhost:4399\nupdate_check: false\n' > "$DEV/agent/config.yaml"`<br>`OVP_ENROLL_TOKEN="$ENR" go run ./agent/cmd/ovp-agent run --config "$DEV/agent/config.yaml" --state-dir "$DEV/agent"; unset ENR`<br>状态目录用命令行参数 `--state-dir` 而不写进 `config.yaml`：Git Bash 只在命令行参数里把 `/tmp/…` 换成 Windows 路径，文件内容里的 `/tmp/…` 会被 Windows 版采集端当成当前盘根目录下的 `\tmp\…`，登记后的设备令牌就落到 `$DEV` 之外，第 1.8 行删不掉。注册令牌经环境变量 `OVP_ENROLL_TOKEN` 传入，不出现在进程列表的命令行里。<br>3. 在网页面板把这台新设备改名为「客厅电脑 🖥️」；<br>4. 在面板新建告警规则：名称「中文规则 🚀」，范围全局，类型指标，指标 `cpu.usage`，条件 `>` `-1`，持续 0 秒（CPU 使用率总是大于 -1，所以规则马上触发）。 | 设备在线；一分钟内网页面板出现一条进行中的告警，标题为「中文规则 🚀: 客厅电脑 🖥️」 | 未验证 |
| 6.2 | 中文和表情的事件 | 告警页由 p4-03 Task 11 完成（第 14 节）。先在 Overview 停一会儿，再切到 Alerts 标签并停在那里做 6.1 第 4 步（告警要在页面打开之后才触发，否则标题来自打开页面时的普通请求，而不是流）。告警出现后，在面板把规则的阈值改成 `1000`，等告警恢复 | 在 Overview 上，设备卡片的 CPU、内存数字随采集端上报变化（每台设备最多每 5 秒一次）。在 Alerts 上，告警触发时不用下拉刷新，进行中列表里就出现这条告警，标题与网页面板逐字相同：汉字和两个表情都正确，没有 `�`、问号或乱码；告警恢复时它从进行中列表消失。这一行检查的是 `expo/fetch` 流式读取与自带的 UTF-8 增量解码器在真机上的效果（预检 C3、D10、D11） | 未验证 |
| 6.3 | 连接保持超过保活周期 | 在采集端的终端按 Ctrl+C 停掉它，让 App 停在 Overview 至少 2 分钟，期间不碰手机（打开开发者选项「保持唤醒状态」并连着电源，免得锁屏） | 一直是「Connected」，不出现「Reconnecting…」。服务端每 20 秒发一次保活；App 45 秒收不到任何数据就会重连，所以如果保活没能及时到达 App，大约 45 秒时会看到「Reconnecting…」 | 未验证 |
| 6.4 | 服务端重启后重连 | 在服务端的终端按 Ctrl+C，等 10 秒，再用 1.3 第 4 步的命令启动 | 停掉后几秒内变为「Reconnecting…」，仍是登录状态，不回到添加服务端首页；服务端起来后最多 30 秒（退避上限）回到「Connected」，不用切到后台 | 未验证 |
| 6.5 | 吊销即退出 | 1. 列出手机设备：`curl -s -b "$DEV/cookies" http://localhost:4399/api/v1/me/mobile-devices`；<br>2. 取这台手机的 `id`，吊销：`curl -s -b "$DEV/cookies" -X DELETE -H 'Content-Type: application/json' -H 'Origin: http://localhost:4399' http://localhost:4399/api/v1/me/mobile-devices/<ID>`；<br>3. App 留在前台看 30 秒；再按 5.1 重新配对，做一遍 1、2 步，这次吊销后马上按 Home 键再回来 | 留在前台时，最迟一个保活周期（20 秒）加上一次重连等待（约 1 秒）后，回到添加服务端首页，顶部显示「Signed out」和「This phone was signed out of <服务端名>. Add the server again to continue.」。切到后台再回来时立即如此。服务端吊销时不会主动发 401，而是在下一次保活时正常结束流，重连时才得到 401（预检 A6） | 未验证 |

## 7. 令牌丢失后的恢复

服务端记录还在、安全存储里的令牌却没了（例如换机恢复时钥匙串没有一起恢复）。这时 App 不能一直以「已登录」状态反复请求，应当把这个服务端标为已退出。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 7.1 | 安卓 | App 已登录并停在 Overview：<br>1. `adb shell am force-stop com.tsix2019.omniviewplus`；<br>2. `adb shell run-as com.tsix2019.omniviewplus rm shared_prefs/SecureStore.xml`（开发构建可调试，`run-as` 不需要 root；只删安全存储，服务端列表在另一个数据库里，不受影响）；<br>3. 从桌面图标打开 App。 | 短暂进入 Overview 后立即回到添加服务端首页，显示「Signed out」横幅；不会停在「Reconnecting…」，也不会反复重试。网页面板里这台手机的记录仍在，因为令牌没有被吊销；手动吊销它。重新配对后一切正常 | 未验证 |
| 7.2 | iOS（需要 Mac） | App 已登录：<br>1. 在模拟器里关掉 App；<br>2. `xcrun simctl keychain booted reset` 清空模拟器的钥匙串；<br>3. 再打开 App。 | 与 7.1 相同 | 未验证（无 Mac） |

## 8. 外观：玻璃、降低透明度、深浅色（p4-02 Task 9–10、Task 16 Step 10）

iOS 各行需要 Mac。iOS 模拟器访问本机服务端用 `localhost`：服务端的 `--public-url` 改为 `http://localhost:4399`（按 1.3 第 4 步改好参数后重启服务端），配对链接用 `xcrun simctl openurl booted "$QR"` 发送（1.6）。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 8.1 | iOS 26 液态玻璃 | 在 iOS 26 或更新的模拟器上运行 `EXPO_NO_TELEMETRY=1 pnpm ios` 并配对。总览内容太短、滚不动时，把「设置 → 辅助功能 → 显示与文字大小 → 更大字体」调到最大，或者把模拟器转成横屏 | 标签栏是液态玻璃（`backgroundColor` 在 iOS 26 上不起作用），选中标签是主题色；总览卡片是玻璃效果；向下滚动时标签栏收缩，向上滚动时恢复 | 未验证（无 Mac） |
| 8.2 | iOS 18 回退 | 在 iOS 18 的模拟器运行时上重复 8.1 | 卡片是系统材质模糊（`blur` 模式，圆角处没有溢出）；标签栏是 iOS 18 的系统样式，背景为主题的表面色；不会崩溃 | 未验证（无 Mac） |
| 8.3 | 降低透明度（iOS） | App 停在 Overview 时，打开「设置 → 辅助功能 → 显示与文字大小 → 降低透明度」，回到 App；再关掉它 | 打开后卡片立即变为不透明表面，不需要重启 App；关掉后恢复玻璃。安卓无法检测这个设置，安卓上卡片保持半透明是预期行为 | 未验证（无 Mac） |
| 8.4 | 安卓的表面 | 在安卓 12 或以上看 Overview 卡片和底部导航；有条件时再在安卓 11 或以下（API 30 及以下的模拟器）看一次 | 安卓 12 以上：卡片是半透明表面加 1 像素高光描边（没有真模糊，这是预期的，见计划 2 规格澄清 9）；底部导航背景为主题表面色，选中标签为主题色。安卓 11 及以下：卡片不透明 | 未验证 |
| 8.5 | 跟随系统深浅色 | 系统切到深色，回到 App；再切回浅色。安卓和 iOS 各做一次 | 背景变黑、文字变白；状态栏文字变浅色；原生大标题头部和标签栏也一起变深色，没有浅色残留。切回浅色时全部恢复 | 未验证 |
| 8.6 | App 内覆盖系统深浅色 | 系统为浅色时在 Settings 标签「Appearance」里选「Dark」，再看 Overview、设备详情和 Settings →「Manage servers」→「Remove」弹出的确认框（点「Cancel」关掉）；反过来再做一次（系统深色，App 选「Light」）；最后选「System」 | 除了 App 自己的配色，原生头部、标签栏和系统弹窗也跟随 App 的选择（`Appearance.setColorScheme`），切换后立即生效、不用重启；选「System」（「跟随系统」）后恢复系统设置 | 未验证 |

## 9. 无障碍与布局

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 9.1 | 读屏：标签栏 | 打开 TalkBack（iOS 为 VoiceOver），在标签栏上逐个滑动 | 每个标签读出名称和「标签」角色，以及第几个、共 4 个；读出当前选中的标签 | 未验证 |
| 9.2 | 读屏：总览 | 在 Overview 上逐项滑动 | 依次读出：大标题；服务端卡片作为一个按钮读出「Server <服务端名>, Signed in as admin, Live updates: Connected」和提示「Opens the server list to switch servers」；四个汇总数字各读一次名称和数字（如「Online, 2, of 3 devices」，可点的两个还读出按钮角色和提示）；搜索框；分组和排序的各个选项（读出选中状态）；每张设备卡片作为一个按钮读出卡片上的每一行：在线设备读出名称、状态和 CPU、内存、磁盘的百分比；离线设备读出名称和「Offline · last seen …」；从未连接的设备读出名称和「Never connected」；有进行中告警或失败探测时，后面再读出「2 alerts firing」「1 probe failing」。卡片里的文字、使用率条和服务端卡片里的连接状态不再是单独的焦点，读屏只停在卡片上（安卓 TalkBack 也一样）；中文系统下各段之间是中文逗号「，」。连接状态和设备状态除了颜色还有文字 | 未验证 |
| 9.3 | 最大字体 | 安卓「设置 → 显示 → 字体大小」和「显示大小」都调到最大；iOS 用 8.1 的最大字体 | 标签名、大标题、卡片各行都完整显示，换行而不是截断或重叠；页面可以滚动，最后一行能滚到标签栏上方，不被标签栏挡住；标签栏仍可点 | 未验证 |
| 9.4 | 横屏与小屏 | 把手机转成横屏；有条件时在小屏设备（如 iPhone SE 或 5 英寸 720p 的安卓）上看一次 | 内容不被刘海、挖孔、Home 指示条或手势条挡住；向上滚动时大标题收成普通标题 | 未验证 |
| 9.5 | 触控区域与对比度 | 安卓上用 Accessibility Scanner 扫描四个标签页和 Settings →「Manage servers」的服务端列表（深色、浅色各一次） | 没有触控区域过小或对比度不足的报告；服务端列表里的「Add a server」按钮和每一行至少 48dp 高 | 未验证 |
| 9.6 | 中文 | 系统语言改为简体中文（安卓「设置 → 系统 → 语言」把「中文（简体）」移到第一位），回到 App | 全部文字为中文：标签为「总览、告警、关注、设置」，大标题、「已连接」、总览页的汇总数字名称、搜索框、分组的「全部分组」、排序选项和设备卡片上的状态（如「离线 · 最后在线 5 分钟前」「从未连接」）都是中文，没有英文残留 | 未验证 |

## 10. 锁定时间（最后做）

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 10.1 | 登录锁定 | 手动输入页选「Use a password」，用 1.4 的 `locktest` 连续输错密码 5 次（`hub/auth/limiter.go`：`LoginMaxFailures = 5`，锁 15 分钟）。<br>模拟器经 `10.0.2.2` 访问时，服务端看到的来源地址和电脑上的浏览器相同，所以锁定期间网页面板也可能登录不了；这就是本节放在最后的原因。 | 第 5 次之后显示「Too many failed sign-in attempts. Try again in 15 minutes.」之类的剩余分钟数，「Sign in」按钮变灰。切到「Use a pairing code」时，这条提示不显示，「Pair」可以点；切回来提示仍在。到时间后「Sign in」恢复 | 未验证 |

## 11. 离线缓存与安卓备份（p4-03 Task 3，可在第 10 节之前做）

本机已经验证过的（Jest 与 prebuild，不必重做）：缓存只写成功的、轻量的查询（不写硬件清单、指标曲线、探测历史和状态页）；每条缓存记着取数时的服务端用户，写盘和恢复时都核对，服务端被退出、移除、换了用户登录或在同一地址重新安装（实例 ID 变化）时，立即从内存和磁盘删掉它的缓存；每条缓存最多保留 7 天；损坏的缓存和别的 App 版本写的缓存直接丢弃，不写日志；缓存里没有令牌。`expo prebuild --platform android` 生成的清单为 `android:allowBackup="false"`、`android:dataExtractionRules="@xml/ovp_data_extraction_rules"`、`android:fullBackupContent="@xml/ovp_backup_rules"`，两份规则只包含除 `SecureStore` 之外的共享偏好，不包含 AsyncStorage 所在的数据库 `RKStorage`。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 11.1 | 离线打开 | App 已登录、总览已显示设备时：<br>1. 打开飞行模式；<br>2. 从最近任务里划掉 App，再打开。 | 直接显示上次的设备列表和汇总数字，上方有黄色横幅「You are offline」和「Showing data from N min ago.」，不白屏、不一直转圈；关掉飞行模式后几秒内刷新，横幅消失 | 未验证 |
| 11.2 | 换用户不串数据 | 1. 以 `admin` 登录，看一眼总览；<br>2. 按 3.13 对同一地址用 `totptest` 登录；<br>3. 马上打开飞行模式，划掉 App 再打开。 | 不出现 `admin` 看到的数据（总览为空或显示需要联网），只可能出现 `totptest` 自己取过的数据 | 未验证 |
| 11.3 | 安卓 12+ 设备间迁移不带走服务端列表与缓存 | 在安卓 12 或以上，App 已登录并看过总览：<br>1. `adb shell bmgr enabled`，若为 false 则 `adb shell bmgr enable true`；<br>2. `adb shell bmgr transport com.android.localtransport/.LocalTransport`；<br>3. 模拟设备间迁移：`adb shell settings put secure backup_local_transport_parameters 'is_encrypted=true,is_device_transfer=true'`；<br>4. `adb shell bmgr backupnow com.tsix2019.omniviewplus`；<br>5. 卸载后从同一个 APK 重新安装（`adb uninstall com.tsix2019.omniviewplus`，再 `adb install <APK>`），安装时系统会从本地传输恢复；<br>6. 打开 App；<br>7. 收尾：`adb shell settings delete secure backup_local_transport_parameters`。 | 重新安装后是全新状态：添加服务端首页，没有服务端记录，离线也看不到之前的设备列表。第 4 步若提示「Backup is not allowed」也算通过（没有数据离开手机），把原文记下来 | 未验证 |

## 12. 曲线与文字替代（p4-03 Task 8，需要 Task 10 的设备详情页）

本机已经验证过的（Jest，不必重做）：每条序列画一条线，颜色取自主题（深浅色各一套）；坐标轴文字和轴线颜色取自主题，1 小时与 24 小时显示「时:分」，7 天与 30 天显示「月-日」；百分比的纵轴固定 0–100，其他单位从 0 开始；最多画 8 条序列；超过 360 个时间点时按时间分段，每段取最大值，尖峰不会被抹掉，而读屏摘要与「Show data」仍按全部原始点计算；前后都没有相邻点的孤立点（例如刚登记的设备只有一个点）画成圆点；非有限数值（NaN、无穷大、空值）不画也不计入统计；统计按时间顺序取最新值和趋势，少于 8 个点或变化不到均值 2% 时读作平稳；坐标轴文字随系统字体放大，最多放大到 1.3 倍；读屏摘要的中英文文字；「Show data」与「Hide data」切换；加载、无数据、出错三种状态。测试里 `victory-native` 是替身：它会调用图表的 `children`，并检查每条线和每组圆点都有点数组和颜色，但不画任何东西。图表本身没有手势（不能拖动、缩放或长按查看数值），所以没有需要另配替代操作的手势；数值经读屏摘要和「Show data」获得。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 12.1 | Skia 与 victory-native 能编译 | 按 1.2 做开发构建 | Gradle 构建成功，`react-native-skia` 2.15.7 与 `victory-native` 43.2.0 在 RN 0.88 新架构下编译通过；打开设备详情不崩溃 | 未验证 |
| 12.2 | 曲线显示 | 打开一台在线设备的详情，依次切换 1 小时、24 小时、7 天、30 天；再打开一台刚登记、只有一两个数据点的设备 | 每张图都画出线，网络图有两条不同颜色的线；只有一个点的序列显示为一个圆点，不是空白；横轴文字可读（短范围为时间，长范围为日期），纵轴带单位（`%`、`KiB/s`、`ms` 等），文字不重叠、不被裁掉；图下方的图例写出每条序列的名称和最新值 | 未验证 |
| 12.3 | 深色模式 | 在 App 的外观设置里切换深色和浅色，回到 12.2 的设备详情 | 线条、坐标轴文字和轴线都随主题变色，在两种背景上都看得清。有 5 条以上序列的图（如多块磁盘）里，第 5–8 条线的颜色（次要文字色、灰色）也要在卡片背景上看得清 | 未验证 |
| 12.4 | 读屏 | 打开 TalkBack（iOS 为 VoiceOver），在设备详情上滑到一张曲线图 | 整张图作为一个「图片」元素读出：标题、时间范围，以及每条序列的最低、平均、最高、最新值和趋势（上升、下降或平稳）；不会逐个读出坐标轴刻度。中文系统下全部为中文 | 未验证 |
| 12.5 | 显示数据 | 在 12.4 的图下面点「Show data」（中文为「显示数据」），再点「Hide data」（中文为「隐藏数据」） | 展开后每条序列一行文字，数字与读屏摘要相同；按钮文字切换为「Hide data」（中文为「隐藏数据」）；收起后文字消失。读屏能聚焦到每一行 | 未验证 |
| 12.6 | 每秒上报时的 1 小时曲线 | 设备详情停在前台（服务端让采集端每秒上报），选 1 小时，停留 5 分钟以上并来回滚动页面 | 滚动不卡顿；短时间的 CPU 尖峰在图上仍能看到；读屏摘要里的最高值与网页面板同一时段的最高值一致 | 未验证 |
| 12.7 | 最大字体 | 按 9.3 把字体调到最大，回到 12.2 | 标题、图例、「Show data」和展开的文字都完整显示并换行；坐标轴文字是 Skia 绘制的，默认 11 号，随系统字体放大但最多放大到 1.3 倍（约 14 号），刻度文字不重叠；更大的字号不再放大是预期的，读屏摘要与「Show data」提供同样的数值 | 未验证 |

## 13. 总览（p4-03 Task 7）

本机已经验证过的（Jest，不必重做）：汇总数字直接用服务端的 `summary`，与网页面板相同；从未连接的设备既不算在线也不算离线，只在「Offline」格下注明「N never connected」，设备卡片写「Never connected」而不是上次在线时间，排在最后；「Problems」排序依次为有告警、离线、探测失败、正常、从未连接，同级按名称（名称里的数字按数值比较，与面板相同）；搜索不分大小写，查名称、主机名、分组、地址和备注，多个词须全部命中；所选分组消失后回到「All groups」；实时事件更新设备的状态和数字并重算在线、离线数字，格式不对的事件被忽略、不发请求；告警事件和列表里没有的设备的事件在约 1 秒后让总览重新读一次，连续多个事件只读一次，重连补数据时取消这次等待；打开页面时只发一个请求；页面在前台、总览标签被选中时每 60 秒重新读一次（失败探测的数字没有实时事件，面板也是每分钟刷新），切到别的标签时既不刷新也不连实时流；App 回到前台时，停在总览上只重新读一次（重新连上实时流时补数据），停在别的标签上一次也不读，等切回总览时再补；离开总览标签时丢弃还在等待的那次重新读取；同一台不在列表里的设备最多只触发一次重新读取；只有下拉才显示刷新圈，「Try again」按钮不显示刷新圈；设备卡片的读屏标签包含卡片上的每一行（中文用中文逗号）；一台设备的实时事件只重画这一张卡片，其他卡片不重画。测试里实时流和网络都是替身。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 13.1 | 数字与面板一致 | 6.1 的采集端在线时，并排打开网页面板的总览和 App 的 Overview；再在采集端的终端按 Ctrl+C 停掉它 | 两边的在线、离线、从未连接、进行中告警和失败探测数字相同（App 把从未连接写在「Offline」格下面）。停掉采集端后几秒内，App 上这台设备变为「Offline · last seen …」，CPU 等数字消失，在线、离线数字随之改变，不用下拉；重新启动采集端后变回在线 | 未验证 |
| 13.2 | 告警和探测数字 | 1. 按 6.1 第 4 步造一条告警，App 停在 Overview；<br>2. 在面板给这台设备加一个必然失败的探测（如 TCP 连 `127.0.0.1:1`），等它第一次检查 | 告警出现后 2 秒左右「Firing alerts」加 1，设备卡片出现「1 alert firing」；探测失败后最多 60 秒「Failing probes」加 1，设备卡片出现「1 probe failing」（探测没有总览事件，靠每分钟的刷新） | 未验证 |
| 13.3 | 搜索、分组、排序 | 在面板给设备设好分组，回到 App 下拉刷新；输入名称的一部分、IP 的一部分；点各个分组；切换四种排序；再在面板把两台设备改名为 `node9` 和 `node10`，选「Name」排序 | 列表即时过滤和排序；`node9` 排在 `node10` 前面（名称里的数字按数值比较，与面板相同；这依赖 Hermes 的 `Intl.Collator` 支持 `numeric`，Jest 里验证的是 Node 的实现）；没有匹配时显示「No device matches」；下拉刷新时出现刷新圈，松手后数据更新、刷新圈消失；实时更新时不会自己冒出刷新圈 | 未验证 |
| 13.4 | 跳转 | 点设备卡片、「Firing alerts」格、「Failing probes」格、服务端卡片 | 分别打开这台设备的详情（标题为设备名，左上角可返回；设备详情见第 16 节）、切到 Alerts 标签、在总览标签内打开探测列表（标题「Probes」，左上角可返回总览；探测页见第 15 节）、切到 Settings 标签并打开服务端列表（标题「Servers」；左上角返回到 Settings 页，而不是空白或直接离开标签——设置栈用 `unstable_settings.anchor = 'index'` 把 Settings 页垫在下面，这一点只在真机上能看到）。四个都不应出现 Expo Router 的「Unmatched Route」 | 未验证 |
| 13.5 | 滚动与标签栏 | 设备多到一屏放不下时（可在面板多登记几台，或用最大字体），在 Overview 上向下滚动，再点一次底部的 Overview 标签 | iOS 26 上标签栏随下滑收缩；点当前标签时列表回到顶部（列表放在 `ScrollView` 里正是为了这两点）。安卓上滚动流畅、最后一张卡片不被底部导航挡住。有条件时在面板登记 50 台以上在线设备（或在一台低端安卓手机上）停在 Overview 几分钟并来回滚动：每台设备每 5 秒一次实时更新时滚动仍然流畅，手机不明显发热（每次更新只重画对应的那张卡片） | 未验证 |
| 13.6 | 回到总览时补上变化 | 停在 Overview，切到 Settings 标签；在采集端的终端按 Ctrl+C 停掉它，等 10 秒，再切回 Overview | 切回后立即（不用下拉）显示这台设备为「Offline」，在线、离线数字已更新，「Connected」在几秒内恢复。切走期间 App 不连实时流，回来时重新读一次总览补上错过的变化 | 未验证 |
| 13.7 | 前后台恢复 | 1. 停在 Overview，按 Home 键，在面板改一台设备的名称，等 10 秒再回到 App；<br>2. 切到 Settings 标签，按 Home 键，再改一次名称，等 10 秒回到 App，再切回 Overview | 第 1 步回来后几秒内出现新名称，不用下拉，不出现刷新圈。第 2 步回到 App 时停在 Settings，切回 Overview 后立即出现新名称。请求次数（第 1 步只读一次总览，第 2 步在 Settings 上一次也不读）只在 Jest 里验证过：服务端不记每个请求，真机上要看次数得在手机和服务端之间加一个代理 | 未验证 |

## 14. 告警（p4-03 Task 11）

本机已经验证过的（Jest，不必重做）：进行中列表一次最多读 200 条，服务端还有更多时列表下方注明「More alerts are firing than are listed here…」，不会悄悄截断；历史分段只列已恢复的告警，与服务端一样按告警 ID（即触发的先后）从新到旧排列，不按恢复时间，所以一条触发很久、刚恢复的告警会排在较后面；每次 50 条，按「Load more」翻页，翻到最后按钮消失；告警页在前台时订阅 `alerts` 主题，`alert.fired` 直接把告警加到进行中列表顶部（含中文和表情的标题原样显示），`alert.resolved` 把它移走，并按 ID 放进已读到的历史页里应在的位置（低于已读范围时留给下一页），都不发请求，格式不对的事件被忽略；告警行和详情页的说明文字按告警的 `facts` 用 App 的语言生成（指标、离线、探测三种，探测种类名走语言包，去掉控制和方向字符），`facts` 为 `null` 或种类不认识时才显示服务端的英文 `detail`；只有运维和管理员看得到「Acknowledge」（左滑按钮和读屏的「Acknowledge」操作），查看者在详情页看到「Only operators and administrators can acknowledge alerts.」；确认是乐观的：点下立即显示「Acknowledged by <用户名>」，服务端的回答再替换它；服务端的回答晚于实时的恢复事件到达时，告警仍显示为已恢复；服务端拒绝时只撤回这次确认（期间收到的恢复保留），显示「Could not acknowledge the alert」和原因，先失败的确认不会被后一次成功的确认盖掉；每行的读屏标签包含「Acknowledged by <用户名>」，确认成功、失败或告警已不存在时都会朗读结果；403 `forbidden` 时 App 重新读 `/api/v1/me`，角色变成查看者后确认入口消失；服务端只在告警记录已不存在时（设备被删除，或超过保留期被清理）对确认返回 404：列表上显示「This alert no longer exists on the server.」并重新读告警列表，详情页上则返回上一页（没有上一页时回到告警列表）；确认已恢复或已确认过的告警，服务端照常返回 200；服务端不会返回 409，若出现按普通失败处理；详情页直接请求 `GET /api/v1/alerts/{id}`（P4-f），读取期间先显示列表里缓存的那一份，服务端没有这条告警时显示「This alert does not exist on the server.」。测试里实时流、网络和左滑组件都是替身，左滑手势本身没有在测试里做过。

先做 6.1，让一条告警处于进行中。一条告警只能确认一次：14.1、14.2、14.4 各需要一条未确认的告警，做下一行之前在面板按 6.1 第 4 步再建一条规则（名称换一个，如「中文规则 2」）。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 14.1 | 左滑确认 | 以 `admin` 登录，打开 Alerts 标签；在进行中的告警上向左滑，点露出的「Acknowledge」（中文为「确认」） | 左滑时行跟手移动，右侧露出确认按钮；点下后按钮收回，行上立即出现「Acknowledged by admin」，确认按钮不再出现；网页面板的告警页同一条告警显示已由 admin 确认。滑到一半松手，行会弹回，不会确认 | 未验证 |
| 14.2 | 读屏确认 | 打开 TalkBack（iOS 为 VoiceOver），在 Alerts 上聚焦这条告警，打开操作菜单（TalkBack：三指点按或上下滑选择「操作」；VoiceOver：转子选「操作」） | 整行读出级别、标题、说明文字、设备和时间；操作里有「Acknowledge」（中文「确认」），选它后效果与 14.1 相同，并朗读「Acknowledged by admin」；读屏焦点仍停在这一行上，不跳到别的元素或页面顶部；再读这一行时，内容末尾多了「Acknowledged by admin」。不用左滑也能确认。TalkBack 可能在朗读「Acknowledged by admin」之外，再把焦点所在行变化后的整行标签读一遍，这是已接受的重复；记下实际听到的内容。VoiceOver 只应听到一次「Acknowledged by admin」 | 未验证 |
| 14.3 | 查看者不能确认 | 1. 在面板「Users」里建一个查看者（viewer）账户，在网页用它登录一次并改好密码（没改密码的账户用密码登录 App 时得到「Change your password in the web panel before signing in here.」，403 `password_change_required`）；<br>2. 在 App 的手动输入页选「Use a password」，地址 `http://10.0.2.2:4399`，用这个账户登录（同一地址的 `admin` 记录被替换）；<br>3. 打开 Alerts。做完再用 `admin` 登录回来。<br>服务端的规则（`hub/api/handlers_auth.go` 的 `CheckPasswordSignIn`，网页登录与 App 的密码登录共用）：只有同时满足三条时才拒绝非管理员（含查看者）用密码登录，返回 403 `password_login_disabled`：服务端设了 `public_url`（1.3 的 `--public-url` 就是）；面板启用了单点登录（`oidc.enabled`）；勾选了「仅允许管理员使用密码登录」（`oidc.disable_password_login`，只有启用单点登录时才能勾选）。管理员从不被拒。被拒时改用二维码：用这个账户登录网页面板，在「账户 → 手机设备 → 添加手机」生成二维码，按第 3 节扫码配对 | 第 2 步：1.3 的服务端是新建的数据目录，没有启用单点登录，所以用密码登录成功。若这个服务端启用了单点登录并勾选了「仅允许管理员使用密码登录」，第 2 步改为显示「Password sign-in is limited to administrators. Pair this phone with the QR code from the web panel instead.」（中文「密码登录仅限管理员使用。请改用网页面板上的二维码为这台手机配对。」），这是预期的，改用二维码配对后继续。<br>第 3 步：进行中的告警左滑没有按钮，读屏操作里没有「Acknowledge」；点开详情只显示「Only operators and administrators can acknowledge alerts.」 | 未验证 |
| 14.4 | 角色被降级后确认 | 以运维账户登录 App 并停在 Alerts；在面板把这个账户改成查看者；回到 App，不切换页面，直接左滑确认一条进行中的告警 | 先短暂显示已确认，随后撤回为未确认，出现红色横幅「Could not acknowledge the alert」和「Your account is not allowed to do this.」；几秒内这条告警的确认按钮消失（App 重新读了角色） | 未验证 |
| 14.5 | 告警详情 | 点一条进行中的告警；再切到「History」，点一条已恢复的告警；在中文系统下各看一遍 | 打开详情不用等待（先显示列表里的那一份），标题、级别、说明文字（中文系统下为中文，如「cpu.usage 当前为 …（阈值 > -1）」）、设备、状态、触发时间、持续时长、触发值都显示；点设备一行打开设备详情（需要 Task 10）；已恢复的告警多一行恢复时间；下拉能刷新 | 未验证 |
| 14.6 | 用链接打开不在列表里的告警 | 先完全关掉 App（从最近任务里划掉）；取一条最早的告警 ID：`curl -s -b "$DEV/cookies" "http://localhost:4399/api/v1/alerts?state=all&limit=200"`，用输出里最后一条的 `id`；再运行 `adb shell am start -W -a android.intent.action.VIEW -d "ovp://alert/<ID>" com.tsix2019.omniviewplus`（iOS 不做） | 直接打开这条告警的详情，内容来自单条告警接口（P4-f，推送打开告警走同一个页面），不出现「This alert does not exist on the server.」 | 未验证 |
| 14.7 | 已被删除的告警（最后做） | 打开 TalkBack；在 Alerts 上点开这台设备的一条进行中、未确认的告警，停在详情页；在面板删除这台设备（它的告警随之删除）；回到 App，不下拉，直接点「Acknowledge」 | 读屏朗读「This alert no longer exists on the server.」（中文为「服务端上已经没有这条告警。」），不是「Could not acknowledge the alert」；页面自动返回告警列表，列表随即重新读取，这条告警消失 | 未验证 |
| 14.8 | 大量进行中的告警（在 14.7 之前做） | 在一台低端安卓手机上，让进行中的告警超过 100 条：在面板按 6.1 第 4 步建一条范围为全局的规则，再多登记几台设备（或把规则复制几份），等告警全部触发；打开 Alerts，上下快速滚动一分钟，再停一分钟 | 滚动不卡顿、不白屏；停着时页面不闪（每行的「Firing · N min ago」每 30 秒刷新一次）；左滑仍然跟手。列表放在 `ScrollView` 里而不是虚拟列表（为了原生标签栏的收缩和点标签回顶），这一行检查的就是这个取舍在告警多时是否还能用 | 未验证 |

## 15. 探测（p4-03 Task 13）

本机已经验证过的（Jest，不必重做）：探测列表一次读取服务端的全部探测（`GET /api/v1/probes?runner=all`，含服务端自己执行的探测），失败的在前，其后依次是尚无结果、正常、已停用，同级按名称；每行写执行方（设备名，或服务端探测写「Server」，总览里没有的设备写「#<ID>」）、种类（10 种都走语言包，App 不认识的种类原样显示）和目标；名称和目标去掉控制和方向字符；点服务端探测打开 `/probe/<ID>`，点设备的探测打开 `/probe/<ID>?device=<设备 ID>`；没有探测时显示「No probes」；读取失败时显示「Try again」，没有旧服务端的「按设备列出」回退（预检 A1）；已有数据时刷新失败保留列表并显示新鲜度横幅；列表在前台时每 60 秒重新读一次（服务端探测没有实时事件，预检 A9），被详情页盖住时既不轮询、也不在 App 回到前台时读，回到列表时立即读一次；只有下拉才显示刷新圈。探测详情：从设备进入时只读这台设备的探测列表、只订阅 `device:<ID>`，`probe` 事件立即更新状态和「Last checked」，不发请求，回到前台时由重连的实时流补数据，不另外再读；不带设备时从全部探测里找，每 60 秒重新读一次，不连实时流；24 小时历史每 5 分钟重新读一次；被别的页面盖住时都不轮询；显示状态、上次检查时间、证书和域名的剩余天数（向下取整，与面板相同；不足一天和已过期分别写「Less than a day left」「Already expired」）、Ping 的丢包率、24 小时可用率（两位小数）、种类、目标、间隔、执行方；心跳（push）和域名到期不画延迟曲线（预检 A12）；采集端不执行的探测（`agent_supported` 为假）按面板的 `probeStatus` 说明原因：列表和详情的状态写「⚠︎ Agent upgrade needed」或「⚠︎ Not available on the device」，排在失败的之后；详情页按设备的能力判断（发布了 `probe.dns` 的第 2 期采集端缺的能力算「设备上不可用」，什么都没发布的旧采集端算「需要升级」），只有这种探测才读设备信息，并且下拉、实时流重连补数据时（不带设备、没有实时流时则在回到前台时）重新读一次，采集端升级后原因随之更新，不用重新打开页面（p4-03 Task 16）；「Runs on」一行写设备名：读了设备信息时取其中的名称，否则取总览缓存里的名称（不为此发请求），都没有时写「Device」；列表没有设备能力，按种类猜（ICMP 和容器算「设备上不可用」，其余算「需要升级」），与面板相同；探测已被删除或链接里的 ID 不合法时显示「This probe no longer exists.」（ID 不合法时不发请求）。写入磁盘缓存时，探测列表里每个探测的 `params` 一律清空：运维和管理员的令牌拿到的多步探测请求头和请求体没有打码，App 又从不显示它们（内存里保留，下次读取时补回）。测试里实时流和网络都是替身。

先做 6.1，让采集端在线。再在一个新的 Git Bash 终端里起一个本机 TCP 监听，供下面的探测连接（这个终端一直开着）：`node -e "require('net').createServer((c)=>c.end()).listen(8765,'127.0.0.1')"`。在面板建三个探测：
- 给 6.1 的设备加 TCP 探测「本机端口」，目标 `127.0.0.1:8765`，间隔 10 秒；
- 服务端探测（Probes 页「New」，执行方选服务端）TCP「服务端端口」，目标 `127.0.0.1:8765`，间隔 10 秒；
- 服务端心跳（push）探测「心跳」，间隔 60 秒，不发心跳。创建时显示的心跳地址不要贴进本文件。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 15.1 | 探测列表 | 在 Overview 点「Failing probes」格；再在中文系统下看一遍 | 在总览标签内打开「Probes」（中文「探测」），左上角返回到 Overview。列出三个探测和 13.2 的失败探测：失败的在最上面，「心跳」写「– No result yet」；「本机端口」一行的副标题是「客厅电脑 🖥️ · TCP port · 127.0.0.1:8765」，服务端的两行写「Server · …」（中文「服务端 · TCP 端口 · …」「服务端 · 心跳（推送）」）。表情和中文名原样显示。读屏逐行读出名称、副标题和状态 | 未验证 |
| 15.2 | 设备的探测：实时状态 | 点「本机端口」，停在详情页；在 TCP 监听的终端按 Ctrl+C，等 20 秒；再重新运行同一条 `node -e …`，等 20 秒 | 头部标题是「本机端口」，有返回按钮。先显示「✓ OK」、「Last checked just now」或「… min ago」、「Availability (24 h)」和「Latency (24 h)」曲线（曲线有文字替代，见第 12 节）。停掉监听后 10 秒左右（不用下拉）变为「✕ Failing」，重新监听后变回「✓ OK」，「Last checked」随之更新（来自 `device:<ID>` 的 `probe` 事件）。「Runs on」一行写设备名「客厅电脑 🖥️」，点它打开这台设备的详情 | 未验证 |
| 15.3 | 服务端探测：每分钟刷新 | 返回列表，点「服务端端口」，停在详情页；在 TCP 监听的终端按 Ctrl+C，等 70 秒；再重新运行监听，等 70 秒 | 「Runs on」一行写「Server」，点它没有反应。停掉监听后最多约 70 秒（探测间隔加 60 秒刷新）变为「✕ Failing」，恢复后同样最多约 70 秒变回「✓ OK」，都不用下拉。下拉时出现刷新圈，松手后消失 | 未验证 |
| 15.4 | 心跳与种类 | 返回列表，点「心跳」 | 显示「– No result yet」、「Last checked never」、「Availability (24 h)」为「—」；没有延迟曲线（心跳没有延迟）；种类写「Heartbeat (push)」（中文「心跳（推送）」），没有「Target」一行 | 未验证 |
| 15.5 | 从「需要关注」进入 | 需要一个证书或域名快到期的 TLS / 域名探测，本机不容易造出来（需要可访问的、证书 30 天内到期的 HTTPS 站点）；有条件时在面板加这样一个服务端 TLS 探测，等它检查一次，打开 Attention 标签，点这一条 | 切到 Overview 标签并打开「Probes」列表；这个探测的详情写「N days left」（向下取整，与面板一致），不足一天写「Less than a day left」，已过期写「Already expired」。没有条件时写「未验证：本机没有快到期的证书」 | 未验证 |
| 15.6 | 删除后的探测 | 停在「本机端口」的详情页，在面板删除这个探测，回到 App 下拉 | 显示「This probe no longer exists.」，不报错；返回列表并下拉后它不再出现 | 未验证 |

做完后在 TCP 监听的终端按 Ctrl+C，并在面板删除这一节建的探测。

## 16. 设备详情（p4-03 Task 10）

本机已经验证过的（Jest，不必重做）：从总览点设备卡片打开 `/device/<ID>`（压在标签栏之上，原生头部的标题是设备名）；头部写状态（离线时写「Offline · last seen …」，从未连接的设备写「Never connected」、不写上次在线时间，二者都不写运行时长）、主机名与地址（磁盘缓存里不存地址（P4-m），离线恢复时只写主机名）、系统、分组、采集端版本、运行时长和实时连接状态；「Open in the web panel」打开 `<服务端地址>/devices/<ID>`；CPU、内存、负载、网络四格数字，采集端不支持的指标写「Not supported」；CPU、内存、磁盘、网络四张曲线，切换 1 小时、24 小时、7 天、30 天时四张图各重新读一次，CPU、内存、网络只取不带标签的总值，磁盘取每个挂载点；采集端不支持的曲线只写「Not supported」、不发请求；超过 8 个挂载点时只画最满的 8 条，图下注明「Drawing the highest 8 of N lines. Show data lists all of them.」；同一张图里采样频率或时间不同的序列连成线而不是散点；只有在同一张图的其他序列照常有数据时，一条序列缺了一段（间隔超过它前后间隔的 3 倍）才断开，整台设备离线的那段时间则与面板一样画成一条直线；超过 8 条时画出的 8 条保持服务端的顺序，所以排名变化时颜色不变；两条序列 ID 相同时不会互相覆盖。分盘用量与磁盘读写、网卡、温度与风扇、GPU 只在有数据时出现；探测失败的排在前面，种类名走语言包，采集端不执行的探测按这台设备的 `capabilities` 写「Agent upgrade needed」或「Not available on the device」（与探测详情页和面板相同），名称去掉控制和方向字符，点探测打开 `/probe/<ID>?device=<设备 ID>`；最近告警读屏时先读级别（如「Critical: Disk almost full, Firing · 2 min ago」），点告警打开 `/alert/<ID>`；硬件清单只列采集端报了的项，没有交换区时不写交换区；没有探测、没有告警、硬件尚未上报、快照尚未上报时各有一句说明；第 2 期快照（容器、磁盘健康、存储池、服务）只按设备的 `capabilities` 显示，快照里的列表为空值或缺字段、存储池状态不认识时照常显示；路由器区块只在设备有 `wan.`、`conntrack.`、`wifi.`、`dhcp.` 指标时出现，写 WAN 是否连通（mwan3 把它下线时注明「mwan3: offline」）、每个检测目标的延迟和丢包、连接数（有上限时写「1500 of 16384」）、Wi-Fi 客户端数（总数加每个网络）和 DHCP 租约数，没有 WAN 时写「No WAN interface reported.」；某一项比这台设备最后一次上报（`last_seen`）早 5 分钟以上时注明「Last reported …」（离线设备不注明，即使服务端每分钟写入的流量值是新的）；GPU 的用量条读出 GPU 的名称；采集端每秒上报时，一次上报只重画头部、数字、路由器和分盘等随之变化的部分，四张曲线、探测、告警、硬件清单和快照列表都不重画；App 回到前台时设备、探测、告警和快照各只读一次（由实时流重新连上时补数据，不再另外按前台刷新）；只有下拉才显示刷新圈，下拉时重新读设备、探测、告警、硬件、曲线和快照；链接里的 ID 不合法时直接显示「This device does not exist on the server.」、不发请求，服务端回答 404 时同样显示；读取失败时显示「Try again」。测试里实时流、网络和图表都是替身。

先做 6.1，让采集端在线；13.2 的失败探测和 6.1 的告警留着，16.6 要用。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 16.1 | 打开与头部 | 在 Overview 点「客厅电脑 🖥️」的卡片；再点「Open in the web panel」（中文「在网页面板中打开」） | 详情页打开时盖住标签栏（标签栏不再显示），头部标题是「客厅电脑 🖥️」，左上角可返回总览。头部写「Online」、主机名 · 地址、系统、「Agent 0.6.0」之类的版本、「Up …」和「Connected」。点按钮后系统浏览器打开网页面板的这台设备（未登录时先到登录页） | 未验证 |
| 16.2 | 实时数字 | 停在详情页，并排打开网页面板的同一台设备；在采集端所在电脑上跑一会儿高负载（如打开几个大网页） | 不用下拉，CPU、内存、网络数字约每秒变化一次（服务端在详情页打开时让采集端每秒上报），与面板的数字基本一致；读屏把每一格读成「CPU, 12.5%」这样的一句 | 未验证 |
| 16.3 | 断开与重连 | 停在详情页，在采集端的终端按 Ctrl+C；等 10 秒；再用 6.1 第 2 步的命令重新运行采集端 | 停掉后几秒内（不用下拉，也不等离线告警）头部变为「Offline · last seen just now」之类，「Up …」一行消失；重新运行后几秒内变回「Online」，数字继续变化 | 未验证 |
| 16.4 | 从未连接的设备 | 在面板的设备设置里新建一台设备，不运行它的采集端；回到 App 的 Overview 下拉，点这台设备 | 头部写「Never connected」（中文「从未连接」），不写「last seen」，版本写「Agent —」；四格数字都是「—」，曲线写「No data in this range.」，不报错 | 未验证 |
| 16.5 | 曲线范围 | 依次点 1 h、24 h、7 d、30 d；在一台有多块磁盘的 Linux 设备上再看磁盘曲线 | 每次切换四张图先显示加载，再显示这个范围的曲线（图表本身的检查见第 12 节）；磁盘图每个挂载点一条线；挂载点超过 8 个时图下写「Drawing the highest 8 of N lines…」，「Show data」列出全部。Windows 采集端不报负载：负载格写「Not supported」 | 未验证 |
| 16.6 | 探测与最近告警 | 在详情页向下滚到「Probes」和「Recent alerts」，点 13.2 的失败探测；返回后点 6.1 的告警 | 失败的探测排在最上面，写「✕ Failing」，副标题是种类和目标（中文系统下种类为中文，如「TCP 端口 · 127.0.0.1:1」）；点它打开探测详情（第 15 节）。告警行有级别徽章、标题和「Firing · N min ago」，读屏先读级别；点它打开告警详情（第 14 节） | 未验证 |
| 16.7 | 分盘、网卡、传感器与硬件 | 在详情页滚到「Disks」「Network interfaces」「Hardware」；有条件时再打开一台带温度传感器或 NVIDIA 显卡的 Linux 设备 | 每个挂载点一条用量条和「已用 / 总量」；每块网卡写下行和上行速率；硬件清单写处理器型号与核数、内存、系统、磁盘与网卡；有传感器或显卡时出现「Sensors」「GPUs」，没有时这两节不出现 | 未验证 |
| 16.8 | 离线打开 | 看过这台设备的详情后，打开飞行模式，从最近任务里划掉 App 再打开，点同一台设备 | 头部、数字和曲线显示上次的数据，上方有「You are offline」横幅；头部只写主机名、不写地址（地址不写进磁盘缓存，P4-m）；「Hardware」不显示上次的清单（硬件清单不写进磁盘缓存，C3），而是加载或出错状态。关掉飞行模式后自动补上 | 未验证 |
| 16.9 | 第 2 期快照 | 在一台装了 Docker 的 Linux 设备上运行采集端（容器快照需要 Docker），打开它的详情；再打开 6.1 的 Windows 设备 | Linux 设备出现「Containers」一节，写「N containers」和每个容器的名称、镜像和「Running」等状态；采集端还没上报时写「The agent has not reported this yet.」。Windows 设备没有任何快照一节 | 未验证 |
| 16.10 | 路由器区块（P4-g） | 需要一台按 `docs/verification/p3-openwrt-agent.md` 装好采集端的 OpenWrt 路由器；打开它的详情。再在 LuCI 里停用一个 WAN 接口（或关掉一个无线网络），等 6 分钟 | 出现「Router」一节：每个 WAN 写「WAN <接口名>」和「✓ Up」/「✕ Down」，每个检测目标一行延迟、一行丢包，「Connections」写「当前 of 上限」，「Wi-Fi clients」写总数，下面每个网络一行。停用后 5 分钟以上，那一行的副标题出现「Last reported N min ago」（服务端一直保留最后的值）。流量账本不在 App 里，点「Open in the web panel」在面板查看。非路由器设备没有这一节。最后在面板给这台路由器设一个流量计划，停掉它的采集端，等 10 分钟再看：头部写「Offline · last seen …」，路由器各行都不出现「Last reported」。没有 OpenWrt 设备时写「未验证：没有 OpenWrt 设备」 | 未验证 |
| 16.11 | 下拉刷新 | 在详情页下拉 | 出现刷新圈，松手后几秒内消失；停在页面上时实时更新不会自己冒出刷新圈 | 未验证 |
| 16.12 | 中文与大字体 | 切到中文系统，再按 9.3 把字体调到最大，从头看一遍详情页 | 所有文字都是中文（设备名、主机名、容器名等来自服务端的原样显示）；四格数字、列表行和按钮的文字完整显示并换行，不被裁掉 | 未验证 |
| 16.13 | 不存在的设备 | 运行 `adb shell am start -W -a android.intent.action.VIEW -d "ovp://device/999999" com.tsix2019.omniviewplus`（iOS 不做）；再在面板删除 16.4 新建的设备，回到 App 打开它的详情（可先停在详情页再删，然后下拉） | 两种情况都显示「This device does not exist on the server.」（中文「设备不存在，可能已被删除。」），不报错、不一直转圈 | 未验证 |
| 16.14 | 每秒上报时的流畅度 | 在一台装了 Docker、跑着十几个以上容器的 Linux 设备上运行采集端（或用一台低端安卓手机），打开它的详情页停留 5 分钟以上，期间来回滚动到曲线和「Containers」列表 | 头部和四格数字约每秒变化一次，滚动流畅不卡顿，手机不明显发热；曲线和容器列表不随每次上报闪烁或重排（每次上报只重画变化的部分，只在 Jest 里验证过） | 未验证 |
| 16.15 | 读屏走一遍 | 打开 TalkBack（iOS 为 VoiceOver），在 16.10 的路由器（没有时用 6.1 的设备）详情页从上到下逐项滑动 | 每个区块标题作为「标题」读出；四格数字读成「CPU, 12.5%」这样的一句；分盘和 GPU 的用量条读出名称和百分比；探测行读出名称、种类与目标、状态；告警行先读级别；路由器各行读出名称、副标题（含「Last reported …」或「mwan3: offline」）和值；按钮读出「Open in the web panel」。中文系统下全部为中文 | 未验证 |

## 17. 生物识别解锁（p4-03 Task 14，决定 P4-h）

本机已经验证过的（Jest，不必重做）：偏好 `biometricLock` 默认关闭，只从存储里的布尔值恢复；锁关闭时遮罩不出现，进入后台也不遮挡；开启后冷启动时遮罩与页面同一帧出现，自动弹出一次系统验证（`disableDeviceFallback: false`，允许设备密码），成功后才显示页面；遮罩下的页面对读屏隐藏、不接受触摸；失败、取消、验证抛出异常都显示「Authentication failed. Try again.」和「Unlock」，连续失败始终锁定、不自己再弹；验证进行中再点「Unlock」不会弹第二次；`lockout` 显示次数过多的说明；`not_enrolled`、`passcode_not_set`、`not_available` 时保持锁定并提示先在系统设置里设置，设置好后同一个按钮能解锁；App 一离开前台（`inactive` 或 `background`）就盖上纯背景（C5），5 分钟内回来直接揭开、不验证；离开满 5 分钟（从第一次离开前台算起）回来就锁定并弹一次验证；系统时钟倒退或只往回拨一部分（单调时钟显示已满 5 分钟）都会锁定（C6）；单调时钟在休眠中停走时仍按系统时钟锁定；iOS 系统验证框本身让 App 变为 `inactive` 时不会反复弹验证；在后台冷启动（例如由通知操作拉起）时等到前台才弹验证；开关打开前检查有没有传感器和已录入的生物识别（检查本身出错按「没有传感器」处理），打开和关闭都要验证一次，失败时不改变；关闭时允许设备密码（生物识别已删除也能关）；开启后生物识别被删除时，设置行写明改用设备密码；`ovp://pair` 链接到达时配对确认页在遮罩下，看不到、按不到、不发送，解锁后仍要点「Pair」才配对。修正轮 1（评审）补充：系统时钟比单调时钟少走 10 秒以上（被往回拨）时也锁定；锁定或遮挡期间扫码页释放相机、不弹相机权限请求，「You are offline」等读屏播报和确认告警的播报不朗读；安卓返回键被吞掉；锁屏可以滚动，iOS 上失败原因会朗读；iOS 上没有可用生物识别时设置行提示可能在系统设置里关了本 App 的面容 ID 权限；回到 App 时设置行重新检查生物识别。修正轮 2：锁开启时调用 `expo-screen-capture` 阻止截屏（安卓 `FLAG_SECURE`，iOS 另加任务切换器模糊），关闭时取消，锁的开关只看到副本为开启时也生效（P4-p）；「锁是否开启」在安全存储里另存一份，偏好损坏时以副本为准、副本读不出时以偏好为准，任一为开启就锁定，开关先写副本、写不进去时设置不变（P4-q）；`pnpm check:manifest` 确认两个渠道都去掉了该模块带来的 `READ_EXTERNAL_STORAGE`、`READ_MEDIA_IMAGES`。测试里系统验证、`AppState`、返回键、时钟、防截屏模块和安全存储都是替身。

先做第 2–3 节，让 App 连上一个服务端。打开锁的开关在设置页（Settings 标签的「Security」分区，p4-03 Task 15）。安卓模拟器上先在系统设置里设好 PIN 并录入一个指纹：录入时按提示运行 `adb -e emu finger touch 1`；验证时 `adb -e emu finger touch 1` 是已录入的手指，`adb -e emu finger touch 2` 是未录入的手指。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 17.1 | 开启 | 在 Settings 打开「Unlock with biometrics」（中文「使用生物识别解锁」），用已录入的手指验证 | 弹出系统验证框，标题「Confirm to turn on the app lock」；验证后开关保持打开，当前页面不被锁住。副标题写「…after 5 minutes away.」 | 未验证 |
| 17.2 | 没有生物识别时开启 | 关掉开关（验证一次），在系统设置里删掉全部指纹（保留 PIN），回到 App 再打开开关 | 不弹验证框，副标题改为「Set up Face ID, Touch ID or a fingerprint in the system settings first.」，开关保持关闭。没有指纹传感器的设备写「This device has no biometric sensor.」。做完重新录入指纹并把开关打开 | 未验证 |
| 17.3 | 冷启动 | 从最近任务里划掉 App，再打开 | 第一帧就是锁屏（「OmniViewPlus is locked」），看不到一帧总览数据；随即弹出「Unlock OmniViewPlus」验证框；验证后显示总览 | 未验证 |
| 17.4 | 失败与重试 | 冷启动后用未录入的手指验证几次，再点验证框的取消 | 锁屏写「Authentication failed. Try again.」和「Unlock」按钮，不自己再弹验证框；点「Unlock」才再弹。连续失败到系统锁定生物识别后，系统改为要求 PIN，或锁屏写「Too many failed attempts…」；始终看不到数据 | 未验证 |
| 17.5 | 设备密码后备 | 冷启动，在验证框里选「Use PIN」（iOS「输入密码」）并输入 PIN | 解锁并显示总览 | 未验证 |
| 17.6 | 开启后删除生物识别 | 保持锁开启，在系统设置里删掉全部指纹（保留 PIN），回到 App 看设置行；再冷启动 | 设置行写「No Face ID, Touch ID or fingerprint is set up now, so the device passcode unlocks the app.」；冷启动时系统直接要 PIN，输入后解锁。做完重新录入指纹 | 未验证 |
| 17.7 | 设备没有任何锁屏凭据 | 保持锁开启，在系统设置里删掉 PIN（同时会删掉指纹，需要输入当前 PIN）；冷启动 App；再重新设好 PIN，点「Unlock」 | 删掉 PIN 后锁屏写「This device has no Face ID, fingerprint or passcode the app can use…」并保持锁定，不会放行；设好 PIN 后点「Unlock」用 PIN 解锁 | 未验证 |
| 17.8 | 任务切换器截图（C5、P4-p） | 锁开启并解锁后停在总览，打开最近任务（安卓方块键，iOS 上滑停住）；再回到 App。然后关掉锁（验证一次），再打开最近任务 | 锁开启时：安卓的缩略图是空白（`FLAG_SECURE`），iOS 的缩略图被模糊或是遮罩，都看不到设备和数字；1 分钟内回来直接显示总览，不要求验证。关掉锁后缩略图恢复为正常画面 | 未验证 |
| 17.9 | 5 分钟规则 | 解锁后按 Home 键；4 分钟后回到 App；再按 Home 键，等 6 分钟后回来 | 4 分钟回来不要求验证；6 分钟回来先看到锁屏并弹一次验证框 | 未验证 |
| 17.10 | 时钟回拨（C6） | 在系统设置里关掉「自动确定日期和时间」。解锁后按 Home 键，等 6 分钟，把系统时间往回拨 10 分钟，回到 App；解锁后再按 Home 键，立即把时间往回拨 1 小时，回到 App。做完重新打开自动时间 | 两次回来都锁定并要求验证（这一行手机一直醒着；休眠中离开再回拨见 17.17） | 未验证 |
| 17.11 | 休眠中离开 | 解锁后按 Home 键，按电源键让手机休眠 6 分钟（不改时间），再唤醒回到 App | 锁定并要求验证（休眠时单调时钟可能停走，这时由系统时钟判断） | 未验证 |
| 17.12 | 锁定时到达的配对链接 | 按 1.5 取一条新链接；划掉 App，按 1.6 发送链接冷启动 App；验证后再看。另做一次：解锁后按 Home 键等 6 分钟，再发送一条新链接 | 两次都先看到锁屏，配对确认页在锁屏之下；验证前什么都不发送；验证后看到配对确认页，点「Pair」才配对 | 未验证 |
| 17.13 | 读屏 | 打开 TalkBack（iOS VoiceOver），冷启动 App，在锁屏上左右滑动 | 只读到锁屏的标题、说明和「Unlock」按钮，读不到锁屏下面的页面 | 未验证 |
| 17.14 | 键盘 | 解锁后在 Settings 进入添加服务端的手动输入页，点地址框调出键盘；按 Home 键等 6 分钟后回来 | 锁屏盖住整个屏幕，键盘已收起 | 未验证 |
| 17.15 | 关闭 | 在 Settings 关掉开关，在验证框点取消；再关一次并验证 | 取消后开关仍打开，副标题写「Authentication failed. Try again.」；验证后关闭，此后冷启动不再锁定 | 未验证 |
| 17.16 | iOS 面容 ID | 需要 Mac 与 iOS 模拟器（Features → Face ID → Enrolled / Matching Face / Non-matching Face）：重做 17.1、17.3、17.4、17.8；中文系统下首次使用时看系统的权限说明 | 首次使用弹出「允许 OmniViewPlus 使用面容 ID 解锁 App。」（英文「Allow OmniViewPlus to use Face ID to unlock the app.」）；面容 ID 框出现和消失时 App 短暂变为 `inactive`，不会反复弹验证框；其余与安卓相同 | 未验证（无 Mac） |
| 17.17 | 休眠加部分回拨（已知缺口，评审 I1） | 关掉「自动确定日期和时间」。解锁后按 Home 键，记下时间 T，按电源键让手机休眠至少 6 分钟；唤醒并解开系统锁屏，把系统时间改成 T 之后约 2 分钟，回到 App。再做一次：同样休眠 6 分钟以上，把时间改成比 T 早 1 小时，回到 App。做完重新打开自动时间 | 第一次：**预期不要求验证、直接打开**。这是已知缺口：`performance.now` 休眠时停走，JS 里无法分辨，修复需要原生的计入休眠的时钟（规格 7.3）。如实记录看到的现象。第二次：锁定并要求验证（时间早于离开时刻） | 未验证 |
| 17.18 | 锁定时的相机 | 解锁后在 Settings 进入添加服务端的扫码页，相机画面出现；按 Home 键等 6 分钟后回来，停在锁屏上看状态栏的相机指示（安卓绿点，iOS 绿点）；验证后再看 | 锁屏期间相机指示熄灭（相机已释放）；验证后回到扫码页，相机重新打开。首次使用相机时的权限请求不会出现在锁屏上，要等解锁后才弹 | 未验证 |
| 17.19 | 锁定时的读屏播报 | 打开 TalkBack（iOS VoiceOver），解锁后停在总览；按 Home 键等 6 分钟后回来，停在锁屏上打开飞行模式；验证后再看 | 锁屏期间听不到「You are offline」；验证后总览上方有离线横幅 | 未验证 |
| 17.20 | 安卓返回键 | 解锁后打开一台设备的详情；按 Home 键等 6 分钟后回来，在锁屏上连按两次返回键；验证后再看 | 锁屏不消失，App 不退到后台；验证后仍停在同一台设备的详情页 | 未验证 |
| 17.21 | 大字体下的锁屏 | 按 9.3 把字体调到最大；冷启动，在验证框点取消 | 锁屏的文字完整显示，「Unlock」可以滚动到并点按；iOS 上 VoiceOver 读出失败原因 | 未验证 |
| 17.22 | 设置行随系统设置更新 | 锁开启时在系统设置里删掉全部指纹（保留 PIN），回到 Settings 看设置行；再重新录入指纹，回到 App | 删掉后设置行写「…so the device passcode unlocks the app.」；重新录入后回到 App 即恢复为「Ask for Face ID…after 5 minutes away.」，不用离开设置页 | 未验证 |
| 17.23 | iOS 拒绝面容 ID 权限 | 需要 Mac：首次使用面容 ID 时点「不允许」（或在「设置 → OmniViewPlus」关掉面容 ID）；关掉锁后再打开开关 | 开关不打开，设置行写「Face ID or Touch ID is not available to OmniViewPlus. If you turned it off for the app, turn it back on in Settings → OmniViewPlus.」 | 未验证（无 Mac） |
| 17.24 | 锁开启时阻止截屏（P4-p） | 锁开启并解锁后停在总览，按系统截屏键（安卓电源加音量下，iOS 侧键加音量上）；再试系统录屏。然后关掉锁，再截一次 | 锁开启时：安卓提示不能截屏或截到黑屏，录屏里 App 是黑的；iOS 截图和录屏里 App 区域是空白。关掉锁后截屏正常 | 未验证 |
| 17.25 | 偏好损坏时锁仍开启（P4-q） | 只能在安卓调试构建里做：锁开启后划掉 App；`adb shell run-as com.tsix2019.omniviewplus` 进入应用目录，用 sqlite3 把 `databases/RKStorage` 表 `catalystLocalStorage` 里键 `ovp.prefs.v1` 的值改成 `{bad`（手机或模拟器上没有 sqlite3 时，先 `adb exec-out run-as … cat databases/RKStorage` 拷到电脑上改好再写回）；再打开 App。做不了时写「未验证：无法改写存储」 | 外观和语言回到默认，但 App 仍先显示锁屏并要求验证；设置页的开关仍显示开启。关掉开关（验证一次）后冷启动不再锁定 | 未验证 |

## 18. 设置与服务端管理（p4-03 Task 15）

本机已经验证过的（Jest，不必重做）：设置页的分区（Server、Notifications、Appearance、Language、Security）与中英文；当前服务端一行写出服务端名、地址和角色，点它或「Manage servers」打开 `/settings/hubs`；「Status pages」一行只对运维和管理员显示（`useStatusPagesAvailable`，按当前服务端存储的角色）；外观与语言的分段按钮写入偏好并显示当前选择；生物识别开关就是第 17 节的开关；「About」还没有任何内容（计划 4 加）。服务端列表：当前服务端写「Current」，已退出的写「Signed out」且点它进入添加服务端流程；点另一个服务端切换并回到 Overview（`router.dismissTo('/overview')`）；移除经 `forgetHub`：先请求 `DELETE /api/v1/mobile/self`（最多 5 秒）再删本机记录，服务端没能确认（离线、超时、5xx，或读不到本机令牌即 `error` 为 `null`）时弹出「Revoke this phone in the web panel」；已登录的服务端读不到本机令牌（`no_session`，安全存储丢了令牌，服务端从未被询问）时弹出较温和的「Server removed」，提醒去网页面板「Account → Phones」看看这台手机是否还在（已退出的服务端移除时不弹）；正常移除后读屏念出「Removed <服务端名>」（锁定时不念）；移除进行中显示「Removing…」（读作「Removing <服务端名>…」），不会重复请求；当前服务端一行的读屏提示是「Opens the overview of this server」；确认框只写「Remove this server?」，不出现服务端名和地址（系统弹窗压在应用锁的遮罩之上），App 锁定时按下确认框的「Remove」不起作用。状态页：与网页面板一样，已发布的点开 `<服务端地址>/status/<slug>`，行里显示的也是这个路径，有自定义域名时只在后面写出「Custom domain …」；草稿不能点；浏览器打不开时页面顶部显示「The browser could not be opened.」；只有 403 `forbidden` 显示只有运维和管理员能看，其他 403（如 `password_change_required`）显示服务端给的原因；其他错误可以重试。测试里路由、系统弹窗、`Linking` 和服务端都是替身。

> **占位已替换（规格澄清 17）**：p4-03 时 Notifications 分区只是占位页。p4-04 Task 11 把 `NotificationsRow.tsx` 和 `NotificationsScreen.tsx` 换成了真正的通知设置，并加了小组件设置页，见第 30 节；18.10 改为看第 30 节。

先做第 2–3 节，让 App 连上 1.3 的服务端（下文称服务端 A，用 `admin` 配对）。18.4–18.8 还要第二个服务端 B：在另一个 Git Bash 终端里按 1.3 设好 `PATH`，用同一个 `DEV` 目录启动
`go run -tags nowebui ./hub/cmd/ovp-hub serve --listen 0.0.0.0:4400 --data-dir "$DEV/data-b" --public-url http://10.0.2.2:4400`，
用 `$DEV/data-b/setup-code` 建它的管理员（`curl -s -H 'Content-Type: application/json' -H 'Origin: http://localhost:4400' -d "{\"setup_code\":\"$(cat "$DEV/data-b/setup-code")\",\"username\":\"admin\",\"password\":\"<密码>\"}" http://localhost:4400/api/v1/setup`，命令前加空格，见 1.5），再在 App 里 Settings →「Manage servers」→「Add a server」→「Enter the address manually」，地址 `http://10.0.2.2:4400`，用密码登录。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 18.1 | 设置页 | 点 Settings 标签，上下滚动；再把系统语言或 App 语言切成中文看一次 | 依次是 Server（当前服务端名、地址和「Administrator」，下面「Manage servers」和「Status pages」）、Notifications（「Alerts on this phone」）、Appearance、Language、Security（「Unlock with biometrics」）。没有任何推送开关，也没有「About」。最后一个分区不被底部导航挡住 | 未验证 |
| 18.2 | 语言 | Language 里依次选「简体中文」「English」「System」；选中文后冷启动一次 | 选中后整个 App 立即换语言，包括标签栏、原生大标题和返回按钮的文字，不用重启；冷启动后仍是所选语言；「System」跟随系统的第一语言 | 未验证 |
| 18.3 | 外观 | 见 2.2 和 8.6 | 同 2.2、8.6 | 未验证 |
| 18.4 | 切换服务端 | 加好服务端 B 后打开 Settings →「Manage servers」，点服务端 A 那一行；再回来点 B | 列表里 B 写「Current」；点 A 后回到 Overview，显示的是 A 的设备和服务端名，没有一帧 B 的数据；再点 B 同样。切换后 Settings 页的当前服务端一行随之改变 | 未验证 |
| 18.5 | 移除（服务端确认） | 当前为 A 时，在列表里点 B 下面的「Remove」，先点「Cancel」，再点一次并确认「Remove」 | 确认框标题「Remove this server?」，不写服务端名和地址。取消后什么都不变；确认后 B 从列表消失，没有第二个提示框。服务端 B 上这台手机已经不在（`GET /api/v1/users/1/mobile-devices`，用 B 的管理员 Cookie；或 B 的网页面板「Account → Phones」） | 未验证 |
| 18.6 | 移除（服务端没能确认，C2） | 按 18.1 前的步骤再加一次 B；在 B 的终端按 Ctrl+C 停掉它；在 App 里移除 B；然后重新启动 B | 点确认后那一行显示「Removing…」，最多约 5 秒后 B 从列表消失，并弹出「Revoke this phone in the web panel」，说明服务端没能让这台手机退出、要去网页面板「Account → Phones」吊销（中文「请在网页面板中吊销这台手机」）。B 重新启动后，它的手机设备列表里仍有这台手机；在那里吊销它 | 未验证 |
| 18.7 | 移除最后一个服务端 | 只剩 A 时移除 A（A 在线） | 移除后 App 直接回到添加服务端首页；A 的网页面板里这台手机已被吊销。做完重新配对 A | 未验证 |
| 18.8 | 确认框与应用锁 | 按第 17 节打开锁，按本节开头再加一次 B。打开 B 的「Remove」确认框不要点；按 Home 键等 6 分钟后回到 App；先在锁屏上方的确认框里点「Remove」，再解锁 | 回来时系统确认框可能还在锁屏之上（安卓切到后台时也可能已被系统关掉，记下现象）；框里没有服务端名和地址。锁定时点「Remove」不起作用：解锁后 B 仍在列表里，服务端 B 上这台手机也还在 | 未验证 |
| 18.9 | 状态页 | 1. 在服务端 A 的网页面板建三个状态页：一个发布、一个不发布（草稿）、一个发布并填上自定义域名（如 `status.example.org`，不必真的解析）；<br>2. App 里 Settings →「Status pages」；<br>3. 点已发布的那个，再回到 App 点草稿；<br>4. 在面板「Users」里建一个查看者（viewer）账户，在网页用它登录一次并改好密码；再在 App 里 Settings →「Manage servers」→「Add a server」→「Enter the address manually」，地址 `http://10.0.2.2:4399`，选「Use a password」用这个账户登录（同一地址的 `admin` 记录被替换；启用了单点登录并只允许管理员用密码登录时会被拒，规则和二维码配对的替代做法见 14.3）；看 Settings。做完再用 `admin` 登录回来 | 列表写出三个页面：标题、`/status/<slug>` 和「Published」/「Draft」；有自定义域名的那行写「/status/<slug> · Custom domain status.example.org」。点已发布的（包括有自定义域名的）都用系统浏览器打开 `http://10.0.2.2:4399/status/<slug>`，与面板状态页列表里的链接相同，内容与面板的公开页一致；点草稿没有反应。查看者登录后看不到「Status pages」一行。App 里不能编辑状态页 | 未验证 |
| 18.10 | 通知入口 | 点 Notifications 下的「Alerts on this phone」 | 打开标题「Notifications」的通知设置页；页面内容按第 30 节检查（p4-03 的占位页已由 p4-04 Task 11 替换） | 未验证 |
| 18.11 | 读屏 | 打开 TalkBack（iOS VoiceOver），在 Settings 和服务端列表里左右滑动 | Appearance、Language 的每个选项读作单选按钮并读出是否选中；服务端行读出名称、地址和「Current」或「Signed out」，当前服务端的提示是「Opens the overview of this server」，其他的是「Switches to this server」；移除按钮读作「Remove <服务端名>」，确认后那一行读作「Removing <服务端名>…」，移除完成时念出「Removed <服务端名>」；生物识别开关读作开关 | 未验证 |

## 19. 需要关注（p4-03 Task 12）

本机已经验证过的（Jest，不必重做）：「Attention」标签读 `GET /api/v1/attention`，按级别分成「Critical (N)」「Warning (N)」「Info (N)」三组（空组不显示），组内按面板的种类顺序、再按标题排列；每行先写种类（如「Alert」「Offline」「Certificate」），再写标题和 App 语言的说明文字，说明按 `kind` 和 `value` 生成：剩余天数向下取整，不足一天写「Less than a day left」，已过期写「Already expired」，单复数分开（预检 B2）；App 不认识的种类显示服务端的英文说明；告警和磁盘健康两种另外附上服务端的原文；读屏先读级别；点「进行中且未确认的告警」切到 Alerts 标签，点带设备的条目打开设备详情，点证书和域名到期打开探测列表；在前台时每 60 秒重新读一次；没有条目时显示「All clear」；读取失败时显示「Try again」。服务端都有这个接口（用户决定 1、预检 A1），所以没有「服务端不支持时隐藏标签」的逻辑。测试里网络是替身。

先做 6.1，让采集端在线，并让 6.1 的告警处于进行中、未确认。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 19.1 | 与面板一致 | 并排打开网页面板的「需要关注」页（`http://localhost:4399/attention`）和 App 的 Attention 标签 | 两边的条目相同、顺序相同（先按级别，再按种类和标题）。6.1 的告警在「Warning (1)」组里（规则是别的级别时在对应的组里），种类写「Alert」，说明写「Firing and not acknowledged」，下面附服务端的原文。中文系统下组名、种类和说明都是中文（如「警告（1）」「告警」「进行中且未确认」） | 未验证 |
| 19.2 | 点条目 | 点 6.1 告警那一行 | 切到 Alerts 标签，进行中列表里有这条告警 | 未验证 |
| 19.3 | 采集端离线 | 在采集端的终端按 Ctrl+C，等 6 分钟（服务端 5 分钟后才列为离线）；停在 Attention 上，不下拉；再点新出现的那一行 | 最多再过 60 秒（每分钟刷新）「Critical」组里出现这台设备，种类「Offline」，说明「Offline for N minutes」（N 为整分钟）；点它打开这台设备的详情。重新运行采集端后，下一次刷新时这一行消失 | 未验证 |
| 19.4 | 读屏 | 打开 TalkBack（iOS VoiceOver），在 Attention 上逐行滑动 | 组名作为「标题」读出；每行读出级别、种类、标题和说明，例如「Warning, Alert, 中文规则 🚀: 客厅电脑 🖥️, Firing and not acknowledged, …」 | 未验证 |

## 20. 端到端走查（p4-03 Task 17，计划的模拟器步骤）

计划的 Task 17 要在安卓模拟器上把整个 App 走一遍，并把结果写进一个空提交。按用户决定 2，本机没有模拟器，所以改为本节，由用户以后实测（预检 B4）。每行对应计划的一步，已有专门检查的地方写明行号，那些行的「做法」照做；本节只补计划里有、前面各节没有的期望。计划的 Step 5 后半（只有第 1 期接口的旧服务端隐藏「关注」标签）按用户决定 1 和预检 A1 删除：App 只连接 v0.6.0 及以上的服务端，它们都有 `GET /api/v1/attention`。Step 11（把结果写进提交说明）由本清单的「结果」列代替。

先做第 1 节的准备和 6.1（至少一台在线的采集端；没有采集端时 20.2–20.4 做不了，写「未验证：没有采集端」）。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 20.1 | Step 1：构建并配对 | 按 1.2 构建；按 1.5 取配对链接，按 1.6 用 `adb shell am start` 发送深链；在确认页勾选明文 http 后点「Pair」 | 进入 Overview（同 5.1） | 未验证 |
| 20.2 | Step 2：总览 | 6.1 的采集端在线时停在 Overview：<br>1. 看顶部服务端卡片和四个数字，并排打开网页面板总览；<br>2. 盯住设备卡片 30 秒；<br>3. 在搜索框输入设备名的一部分，再清空；<br>4. 有分组时点一个分组，再点「All groups」；<br>5. 排序切到「Name」；<br>6. 下拉；<br>7. 点「Failing probes」，返回；点「Firing alerts」。 | 1. 卡片写服务端名、「Signed in as admin」和「Connected」；四个数字与面板相同（13.1）。<br>2. CPU、内存、磁盘的数字和用量条随实时事件变化（每台设备最多每 5 秒一次），不用下拉。<br>3–5. 列表只剩匹配的设备、按分组筛选、按名称排序（13.3）。<br>6. 出现系统的刷新圈，松手后消失。<br>7. 打开探测列表「Probes」；切到 Alerts 标签（13.4） | 未验证 |
| 20.3 | Step 3：设备详情 | 在 Overview 点一台在线设备，依次做 16.1、16.2、16.5、12.4、12.5、16.6、16.7；有条件时做 16.9（装了 Docker 的 Linux 采集端） | 原生头部标题是设备名；实时数字约每秒变化；四张曲线有数据，切到「7 d」「30 d」时重新加载；TalkBack 聚焦 CPU 曲线时读出「CPU usage, last 24 hours. CPU: lowest …, average …, highest …, latest …, steady.」之类（中文系统下为中文）；「Show data」展开文字统计；分盘、网卡、探测、最近告警、硬件各节有内容；Windows 采集端的「Load」写「Not supported」；Linux 加 Docker 的采集端有「Containers」一节；「Open in the web panel」用浏览器打开 `http://10.0.2.2:4399/devices/<ID>` | 未验证 |
| 20.4 | Step 4：告警 | 1. 以 `admin` 登录，停在 Alerts 标签的「Firing」；<br>2. 在面板按 6.1 第 4 步再建一条规则（名称换成「中文规则 3」，条件 `cpu.usage` `>` `1` 也可以），等它触发；<br>3. 左滑这条告警点「Acknowledge」；<br>4. 点开它，点「Device」一行，返回；<br>5. 切到「History」，再切回「Firing」；在面板把这条规则的阈值改成 `1000`（或删除规则），等告警恢复，再切到「History」；<br>6. 按 14.3 以查看者登录，看 Alerts。 | 2. 不用下拉，告警出现在进行中列表顶部；行的左边是级别色条，行内有「Warning」或「Critical」徽章（与规则级别一致）。<br>3. 行上立即出现「Acknowledged by admin」（14.1）。<br>4. 详情页打开设备详情（14.5）。<br>5. 告警恢复后从「Firing」消失，不用下拉；「History」里出现这条告警，写「Resolved · …」。<br>6. 左滑没有按钮，详情页写「Only operators and administrators can acknowledge alerts.」（14.3） | 未验证 |
| 20.5 | Step 5：需要关注 | 做 19.1、19.2 | 底部有「Attention」标签，列表与面板 `/attention` 一致（旧服务端的部分已删除，见本节开头） | 未验证 |
| 20.6 | Step 6：离线与缓存 | 1. 打开 Overview 和一台设备的详情，等数据加载完；<br>2. 停在设备详情上打开飞行模式，等 30 秒；返回 Overview 再看；<br>3. 从最近任务里划掉 App，仍在飞行模式下重新打开；<br>4. 关闭飞行模式。 | 2. 两页都出现黄色横幅「You are offline」和「Showing data from N min ago.」（中文「当前离线」「显示的是 N 分钟前的数据。」），数据仍在；实时状态变为「Reconnecting…」。<br>3. 总览直接显示缓存的设备和数字，带离线横幅，没有空白的加载页（同 11.1）。<br>4. 几秒内横幅消失，数据刷新，实时状态回到「Connected」 | 未验证 |
| 20.7 | Step 7：前后台 | 服务端不记录实时流的连接，所以用一个只记录流开关的代理看：<br>1. 把下面的代码存为 `$DEV/stream-log.mjs`，`node "$DEV/stream-log.mjs"` 启动（一直开着）；<br>2. 在 App 的 Settings →「Manage servers」→「Add a server」→「Enter the address manually」，地址 `http://10.0.2.2:4401`，勾选明文警告，选「Use a password」用 `admin` 登录（这是一个新地址，列表里会多一个服务端）；<br>3. 停在 Overview，按 Home 键，在面板按 6.1 第 4 步再建一条规则（名称「后台规则」），等它在面板触发；10 秒后回到 App，切到 Alerts；<br>4. 做完在「Manage servers」里移除 `10.0.2.2:4401` 这一条，按 Ctrl+C 停掉代理，在面板删除「后台规则」。<br>代理代码：<br>`import http from 'node:http'; http.createServer((req, res) => { const stream = req.url.startsWith('/api/v1/stream'); const up = http.request({ host: '127.0.0.1', port: 4399, path: req.url, method: req.method, headers: req.headers }, (r) => { if (stream) console.log(new Date().toISOString(), 'stream open', r.statusCode); res.writeHead(r.statusCode, r.headers); r.pipe(res); }); up.on('error', () => { res.writeHead(502); res.end(); }); res.on('close', () => { if (stream) console.log(new Date().toISOString(), 'stream closed'); up.destroy(); }); req.pipe(up); }).listen(4401, '0.0.0.0');` | 按 Home 键后几秒内代理打印「stream closed」；回到 App 时打印「stream open 200」，实时状态短暂「Connecting…」后回到「Connected」（5.4）。在后台时触发的「后台规则」告警在切到 Alerts 后已在进行中列表里，不用下拉（重新连上后自动补数据） | 未验证 |
| 20.8 | Step 8：生物识别 | 按第 17 节开头录入指纹，做 17.1、17.3、17.9 | 冷启动出现「OmniViewPlus is locked」并弹出系统验证，`adb -e emu finger touch 1` 后进入；后台 6 分钟回来再次锁定，不足 5 分钟回来不锁 | 未验证 |
| 20.9 | Step 9：外观、语言、多服务端 | 1. 做 18.2，再在「Appearance」依次选「Dark」「Light」「System」（8.6）；<br>2. 按第 18 节开头加服务端 B，做 18.4；<br>3. 在 B 的 Overview 停一会儿，切回 A，按 18.5 移除 B；再按第 18 节开头把 B 加回来，看它的 Overview。 | 1. 立即生效，各页面没有英文或中文残留（规格 14.9）。<br>2. 切换后底部标签回到 Overview，数据换成另一个服务端的，没有一帧旧服务端的数据。<br>3. 移除前有确认框；加回 B 后先显示加载占位，再显示 B 的数据，不会先闪一下移除前缓存的设备列表（移除时缓存一起删掉了） | 未验证 |
| 20.10 | Step 10：iOS | 需要 Mac，不需要 Apple 开发者账号：按 1.7 在 iOS 26 或更新的模拟器上运行，重做 20.2、20.3、20.4、20.9；再做 8.3 和 17.16 | 卡片和数字块是液态玻璃（8.1）；曲线正常绘制；左滑确认跟手；打开「降低透明度」后卡片变为不透明（8.3）；面容 ID 用 `Features → Face ID → Enrolled` 与 `Matching Face` 按 20.8 验证（17.16） | 未验证（无 Mac） |

## 21. 发布构建合并后的权限（p4-04 Task 1）

`pnpm check:manifest` 只看得到 `expo prebuild` 生成的 App 清单和自动链接的原生库自己的清单。Maven 依赖的清单要到 Gradle 构建时才合并进来：`expo-notifications` 无条件依赖 `firebase-messaging`（有没有 `google-services.json` 都一样），`expo-background-task` 和 `expo-widgets` 依赖 WorkManager，androidx.core 还会加一个本 App 专用的权限。本节用真正的 release 构建核对合并后的结果。需要第 1.1 行的 Android SDK；只用不签名的 release 构建，不需要也不要生成任何签名密钥。

做法（两种渠道各做一次，`<渠道>` 为 `store` 或 `direct`）：
1. 在 `mobile/` 下：`OVP_CHANNEL=<渠道> EXPO_NO_TELEMETRY=1 npx expo prebuild --platform android --clean --no-install`；
2. `cd android && OVP_CHANNEL=<渠道> OVP_ANDROID_UNSIGNED_RELEASE=1 ./gradlew assembleRelease`，产物是 `app/build/outputs/apk/release/app-release-unsigned.apk`（文件名不对，说明签名开关没有生效，也记下来）；
3. `"$ANDROID_HOME"/build-tools/<版本>/aapt2 dump permissions app/build/outputs/apk/release/app-release-unsigned.apk`。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 21.1 | store 渠道合并后的权限 | 按本节做法，`<渠道>` 为 `store` | 有：`INTERNET`、`CAMERA`、`USE_BIOMETRIC`、`USE_FINGERPRINT`、`ACCESS_NETWORK_STATE`、`ACCESS_WIFI_STATE`、`DETECT_SCREEN_CAPTURE`、`VIBRATE`、`POST_NOTIFICATIONS`、`RECEIVE_BOOT_COMPLETED`（expo-notifications、expo-task-manager、WorkManager）、`WAKE_LOCK`（firebase-messaging、WorkManager）、`com.google.android.c2dm.permission.RECEIVE`（firebase-messaging）、`FOREGROUND_SERVICE`（WorkManager）、`com.tsix2019.omniviewplus.DYNAMIC_RECEIVER_NOT_EXPORTED_PERMISSION`（androidx.core）。<br>没有：`REQUEST_INSTALL_PACKAGES`、`SYSTEM_ALERT_WINDOW`、`com.google.android.gms.permission.AD_ID`、`READ_EXTERNAL_STORAGE`、`WRITE_EXTERNAL_STORAGE`、`READ_MEDIA_IMAGES`。<br>列表之外的权限原样抄进「结果」栏，由维护者判断是加进 `scripts/check-manifest.mjs` 的允许列表（写明原因）还是在 `app.config.ts` 里屏蔽 | 未验证 |
| 21.2 | direct 渠道合并后的权限 | 按本节做法，`<渠道>` 为 `direct` | 与 21.1 相同，另外多一个 `REQUEST_INSTALL_PACKAGES`（只有 direct 渠道能安装下载的更新）；同样没有 `SYSTEM_ALERT_WINDOW`、`AD_ID` 和三个存储与媒体权限 | 未验证 |

## 22. 推送能力与注册（p4-04 Task 6）

本机已经验证过的（Jest，不必重做）：
- 能否收原生推送：安卓要求构建时带了 `google-services.json`（`extra.fcm`），否则为「noFcm」；iOS 要求以 `OVP_IOS_PUSH=1` 构建（`extra.iosPush`，决定 P4-r）**并且**内嵌描述文件有 `aps-environment`，否则为「noApns」。默认的 iOS 构建根本不去读描述文件；读描述文件出错时按「noApns」处理，不会崩溃。
- 只上报原生令牌：APNs 令牌是 32–200 位十六进制（转成小写），FCM 令牌是 1–4096 个可打印 ASCII 字符，规则与服务端相同；`ExponentPushToken[…]` 一律拒绝。错误信息里不带令牌。令牌不写日志、不进查询键、不写磁盘：磁盘上只存每个服务端的回答（`ovp.pushStatus.v1`：是否已注册、有没有可用中继、上次的错误键和时间）。
- 没有可用中继时（所有已登录的服务端都报告 `push_available: false`），开启推送直接返回「unavailable」：不建渠道、不弹权限框、不取令牌（用户决定 3、P4-c）。服务端是否有中继，配对或登录时从会话的 `hub.push_available` 记下，之后每次 `PUT /api/v1/mobile/push` 的回答都会更新。
- 开启顺序：先建三个安卓渠道（`ovp_alerts`、`ovp_critical`、`ovp_ongoing`），再等 App 锁的遮挡消失，才请求通知权限；权限被拒或取不到令牌时推送保持关闭。重新注册（启动、偏好改变、新会话）从不弹权限框。
- 服务端暂时连不上时，保留它上一次的回答（是否已注册、有没有中继），只记错误（P4-k：中继或服务端暂时不可用，令牌保留）。关闭推送时注销失败的服务端，下次启动重试注销。
- 新会话（新服务端、同地址重新配对、换用户登录）保存后立即记录 `push_available`；推送开着时立即向所有服务端重新注册，新会话不用等下次启动。移除服务端时 App 调用 `DELETE /api/v1/mobile/self`，服务端连同这台手机的推送令牌一起删除；被服务端退出（401）时会话本来就已失效。

下面各行需要通知设置页（p4-04 Task 11）和真实的推送条件：Firebase 项目、Apple 付费开发者账号和推送中继，v0.6.0 都不准备（用户决定 3、P4-c）。没有这些条件的行写「未验证」和原因。不要把推送令牌贴进本文件，也不要贴进 issue 或截图。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 22.1 | 没有 FCM 的安卓构建 | 用第 1.2 行的开发构建（没有 `google-services.json`），打开通知设置页 | 没有推送开关，没有系统的通知权限弹窗，只有改用 ntfy、Bark 等自托管渠道的说明；App 不崩溃 | 未验证 |
| 22.2 | 默认的 iOS 构建（没有 `OVP_IOS_PUSH`） | 需要 Mac：按 1.7 运行，打开通知设置页 | 同 22.1，没有推送开关、没有权限弹窗、不崩溃（P4-r） | 未验证（无 Mac） |
| 22.3 | 服务端没有中继 | 用带 FCM 的构建（需要 Firebase 项目）连接第 1.3 行的服务端（没有启用的 App 渠道），打开通知设置页 | 推送入口隐藏，从不弹通知权限框；页面引导改用自托管渠道 | 未验证（无 Firebase） |
| 22.4 | 安卓 13+ 首次开启推送 | 带 FCM 的构建；服务端在面板里加一个 App 渠道（需要推送中继）；在通知设置页打开推送 | 系统权限框之前，「设置 → 应用 → OmniViewPlus → 通知」里已有「Alerts」「Critical alerts」「Ongoing critical alert」三个渠道（中文系统下为「告警」「严重告警」「持续中的严重告警」）；同意后开关保持打开 | 未验证（无 Firebase、无中继） |
| 22.5 | 上报的是原生令牌 | 22.4 之后在电脑上 `curl -s -b "$DEV/cookies" http://localhost:4399/api/v1/me/mobile-devices` | 这台手机 `push_enabled` 为 `true`、`push_provider` 为 `fcm`（iPhone 为 `apns`）；响应里没有令牌本身。`adb logcat -d` 和服务端日志里搜不到令牌 | 未验证（无 Firebase、无中继） |
| 22.6 | 真实推送送达 | 让一个告警触发：App 在前台、在后台、被从最近任务里划掉各做一次 | 30 秒内收到推送（ROADMAP 第 4 期验收标准）；严重告警走「Critical alerts」渠道 | 未验证（无 Firebase、无中继，用户决定 3） |
| 22.7 | iOS 真实推送 | 需要 Mac 和 Apple 付费开发者账号：以 `OVP_IOS_PUSH=1` 构建并用带推送的描述文件签名，重复 22.4–22.6 | 上报 `apns`，`env` 与描述文件一致（开发描述文件为 `sandbox`）；严重告警为时效通知 | 未验证（无 Mac、无付费账号） |
| 22.8 | App 锁住时不弹权限框 | 开启第 17 节的 App 锁；在通知设置页点开启后立即按电源键锁屏，再回到 App | 解锁 App 之前不出现系统权限框；解锁后才出现 | 未验证（无 Firebase、无中继） |
| 22.9 | 新令牌后重新注册 | 令牌轮换无法手动触发，用卸载重装代替：22.5 之后卸载 App、重装、重新配对并打开推送，再看 22.5 的接口 | 新的手机行 `push_enabled` 为 `true`。旧的手机行还在（卸载不会通知服务端），在网页上吊销它 | 未验证（无 Firebase、无中继） |
| 22.10 | 换用户或重新配对后立即注册 | 推送开着时，在同一地址用另一个用户重新配对（第 18 节），不重启 App，看 22.5 的接口（用新用户的 Cookie） | 新用户名下这台手机立即是 `push_enabled: true`，不用等下次启动 | 未验证（无 Firebase、无中继） |
| 22.11 | 移除或退出后不再收到推送 | 按 18.5 移除服务端；另做一次：在网页面板吊销这台手机。之后再触发告警 | 两种情况都不再收到这个服务端的推送；移除时吊销失败（离线）的提示照第 18 节处理，用户在网页吊销后同样不再收到 | 未验证（无 Firebase、无中继） |
| 22.12 | 关闭推送 | 在通知设置页关闭推送，看 22.5 的接口；再在飞行模式下关闭一次，恢复网络后重启 App | 第一次立即变为 `push_enabled: false`；飞行模式下关闭的那次在重启后变为 `false` | 未验证（无 Firebase、无中继） |

## 23. 检查更新与安卓安装（p4-04 Task 5）

本机已经验证过的（Jest，所有网络请求和原生模块都是替身，没有联系过 GitHub，不必重做）：
- 只有 `direct` 渠道检查更新。`store` 渠道（`features.inAppUpdate` 为假）的自动检查和手动检查都不发任何请求，也不会下载或安装。
- 检查只请求一次 GitHub API（`/releases/latest`，不走镜像），忽略预发布版本。有新版本时，iOS 和不能安装的构建只给发布页链接；发布页地址不在本仓库 `releases/` 下时改用 `releasesUrlFor(features)` 的发布列表。
- 内置的发布公钥还是全零占位（没有维护者密钥）时，安卓检查直接返回「no_key」，不下载 `SHA256SUMS`，也不提供安装，只能去发布页（fail closed）。
- 有密钥时：先按 API 的 `size` 拒绝超过 512 MiB 的 APK；`SHA256SUMS`（最多 1 MiB）和 `SHA256SUMS.sig`（最多 1 KiB）只从 GitHub 下载（可加镜像前缀），签名与 Go 的 `internal/ghrelease` 同样严格；APK 必须以 API 给出的版本号命名并列在签名过的 `SHA256SUMS` 里，才提供「下载并安装」。
- 下载时重定向由 App 自己逐跳检查，只跟随到 https 的 GitHub 发布下载主机（`github.com`、`objects.githubusercontent.com`、`release-assets.githubusercontent.com`；`raw.`、`gist.` 等放用户内容的主机不算）或下载开始时的同一来源（GitHub 或用户设的镜像），最多 10 跳；跳到其他主机时直接拒绝，不会去连那个主机。请求只带 `User-Agent: OmniViewPlus`，不带也不保存 Cookie（`credentials: 'omit'`；GitHub API 查询同样如此）。
- APK 边下载边写进 App 私有的缓存目录 `cache/updates/`：声明的长度超过上限时不建文件，下载中途超过上限立即中断。下载失败、校验失败、安装器打不开、安装器返回之后都删除文件；下次启动和下次安装前清掉上次留下的文件。
- 文件的 SHA-256 与签名列表不一致（或者算不出）时删除文件，不打开安装器，也没有「仍然安装」。
- 校验通过后，先等 App 回到前台（AppState 为 `active`）并且没有被 App 锁遮挡，再打开系统安装器：App 锁关着时在后台也不会启动安装器。最多等 10 分钟，超时放弃并删除文件；安装器 10 分钟内没有返回（或启动被系统拦下、一直没有结果）时同样放弃并删除文件，之后可以重试。
- 每个请求都有时限（Fix round 1）：连续 30 秒收不到响应或数据就中断；GitHub API、`SHA256SUMS` 和 `.sig` 总共最多 2 分钟，APK 最多 30 分钟。中断后删除已下载的部分，「检查更新」和「下载并安装」都可以重来，不会一直停在「检查中」或「下载中」。上次启动留下的 APK 在下次启动时删除；正在安装时请求的清理推迟到安装结束。
- 只有网络失败不计入「每天一次」：没有密钥、签名不对、APK 不在列表里这类重试也没用的失败按已检查记下，不会每次启动都重新下载。
- 与服务端的所有请求（接口和实时推送）也不带、不保存 Cookie：服务端靠令牌认证这台手机。
- 镜像地址带用户名或密码、查询参数或片段时视为无效，不会使用。错误信息里没有下载地址和底层错误。

下面各行需要「关于」页（p4-04 Task 12）、维护者的发布密钥（`internal/ghrelease/pubkey.go` 与生成的 `src/config/meta.ts`），以及 GitHub 上一个比手机上已装版本更新、带 APK 与签名 `SHA256SUMS` 的正式发布。没有这些条件的行写「未验证」和原因。安卓只允许用同一证书签名的 APK 覆盖安装：第 1.2 行的开发构建用调试密钥签名，装发布版 APK 时系统安装器会报签名冲突，这时只检查到「安装器打开并读到了文件」为止；完整的升级要在装着 v0.6.0 正式版的手机上等下一个正式版（例如 v0.6.1）。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 23.1 | 没有发布密钥的构建 | 用第 1.2 行的开发构建（公钥是全零占位），以低于最新正式版的版本号构建（例如 `OVP_VERSION=0.5.9`），在「关于」页点「检查更新」；然后 `adb shell run-as com.tsix2019.omniviewplus ls cache` | 显示「这个构建没有发布密钥」的提示和去发布页的链接，没有「下载并安装」按钮；`cache` 下没有 `updates` 目录 | 未验证 |
| 23.2 | store 渠道 | `OVP_CHANNEL=store` 构建（第 21 节做法），打开「关于」页；在电脑上用 Android Studio 的 Network Inspector 看请求 | 没有检查更新的入口；启动和停留期间没有发往 `api.github.com` 的请求 | 未验证 |
| 23.3 | 提供 APK | 内置真实公钥、版本号低于最新正式版的 direct 构建，点「检查更新」 | 显示新版本号和「下载并安装」；Network Inspector 里只有一次 `api.github.com/repos/tsix2019/omniviewplus/releases/latest`，请求头只有 `Accept` 和 `User-Agent: OmniViewPlus`；`SHA256SUMS`、`.sig` 从 `github.com` 跳到 `release-assets.githubusercontent.com`（或 `objects.githubusercontent.com`）下载 | 未验证（没有维护者密钥和新版本） |
| 23.4 | 下载、校验与系统安装器 | 23.3 之后点「下载并安装」；下载中运行 `adb shell run-as com.tsix2019.omniviewplus ls -l cache/updates` | 页面依次显示下载、校验、打开安装器三个阶段；`cache/updates` 里只有 `OmniViewPlus_<版本>_android.apk`，大小与发布页一致；随后出现系统安装器（`expo-intent-launcher` 的 `ACTION_VIEW`，`content://` 地址来自 expo-file-system 的 FileProvider，`FLAG_GRANT_READ_URI_PERMISSION`） | 未验证 |
| 23.5 | 未允许「安装未知应用」 | 第一次做 23.4 时（或先在系统设置里关掉本 App 的「安装未知应用」） | 系统先弹出去设置的提示；允许后返回，安装器继续。App 没有自己弹任何对话框 | 未验证 |
| 23.6 | 取消安装后删除文件 | 在系统安装器里点「取消」，回到 App 后再看 `cache/updates` | App 回到「有新版本」的状态，可以再点一次；`cache/updates` 为空 | 未验证 |
| 23.7 | 安装后清理 | 在装着正式版的手机上完成一次升级（见本节开头），打开新版本，再看 `cache/updates`（正式版不可调试，`run-as` 不可用时改为在系统设置里看本 App 的缓存大小） | 升级成功，App 版本号变为新版本；新版本启动后旧的 APK 被删除（缓存不再有约一个 APK 大小的占用） | 未验证（需要两个正式版） |
| 23.8 | 篡改的 APK 被拒绝 | 在电脑上用一个会改坏 APK 的本地镜像：把下面的代码存为 `$DEV/mirror.mjs`，`TAMPER=1 node "$DEV/mirror.mjs"` 启动；在「关于」页把下载镜像设为 `http://10.0.2.2:8080`（真机用电脑的局域网地址），检查更新后点「下载并安装」。<br>镜像代码：<br>`import http from 'node:http'; const env = process.env; http.createServer(async (req, res) => { if (env.COOKIE === '1') console.log('cookie:', req.headers.cookie ?? '(none)'); const url = req.url.slice(1); if (!url.startsWith('https://github.com/')) { res.writeHead(404); res.end(); return; } if (env.REDIRECT === '1' && url.endsWith('.apk')) { res.writeHead(302, { location: 'https://example.com/x.apk' }); res.end(); return; } const r = await fetch(url); const buf = Buffer.from(await r.arrayBuffer()); if (env.TAMPER === '1' && url.endsWith('.apk')) buf[buf.length - 1] ^= 1; const headers = { 'content-length': buf.length }; if (env.COOKIE === '1') headers['set-cookie'] = 'probe=1; Path=/'; res.writeHead(r.status, headers); if (env.STALL === '1' && url.endsWith('.apk')) { res.write(buf.subarray(0, 1024)); return; } res.end(buf); }).listen(8080, '0.0.0.0');` | 显示校验失败（文件与 `SHA256SUMS` 不一致），没有打开安装器，也没有「仍然安装」；`cache/updates` 为空。不设 `TAMPER` 重启镜像再试一次，能正常走到 23.4 的安装器 | 未验证 |
| 23.9 | 镜像跳到其他主机 | 用 `REDIRECT=1 node "$DEV/mirror.mjs"` 重启 23.8 的镜像，再点「下载并安装」 | 显示下载失败；Network Inspector 里没有发往 `example.com` 的请求 | 未验证 |
| 23.10 | 下载中断 | 下载大文件时打开飞行模式 | 显示下载失败，`cache/updates` 为空；关闭飞行模式后可以重试 | 未验证 |
| 23.11 | App 锁住时不弹安装器 | 开启第 17 节的 App 锁；点「下载并安装」后立即按 Home 键，等下载完成后再回到 App | 先出现 App 的锁屏，解锁之前看不到系统安装器；解锁后才出现 | 未验证 |
| 23.12 | iOS | 需要 Mac：按 1.7 运行内置真实公钥、版本号较低的构建，在「关于」页检查更新 | 只有「打开发布页」，没有下载或安装；不会请求 `SHA256SUMS` | 未验证（无 Mac） |
| 23.13 | 每天自动检查一次 | 内置真实公钥的 direct 构建，「关于」页打开自动检查；冷启动两次，把系统时间往后调 25 小时再冷启动 | 第一次冷启动检查一次，第二次不检查，调时间后再检查一次（Network Inspector 里各一次 `releases/latest`）；关掉自动检查后冷启动不再请求 | 未验证 |
| 23.14 | 下载卡住（Fix round 1） | 用 `STALL=1 node "$DEV/mirror.mjs"` 重启 23.8 的镜像（只发 APK 的前 1 KiB，然后不再发数据也不断开），点「下载并安装」，等 40 秒；然后 Ctrl+C，不带 `STALL` 重启镜像，再点一次 | 约 30 秒后显示下载失败，`cache/updates` 为空，按钮可以再点；第二次正常走到 23.4 的安装器 | 未验证 |
| 23.15 | 更新请求不带 Cookie | 用 `COOKIE=1 node "$DEV/mirror.mjs"` 重启镜像（每个响应都设 Cookie，并在终端打印收到的 `cookie` 头），连续点两次「检查更新」，再点「下载并安装」 | 镜像终端里每个请求都打印 `cookie: (none)` | 未验证 |
| 23.16 | 关掉 App 锁、下载中按 Home | 关闭第 17 节的 App 锁；点「下载并安装」后立即按 Home 键，等下载完成后再等 1 分钟，然后回到 App；另做一次：离开超过 10 分钟再回来 | 在后台时不出现系统安装器；回到 App 后才出现。离开超过 10 分钟时，回来看到安装失败，`cache/updates` 为空，可以重新下载 | 未验证 |
| 23.17 | 服务端请求不带 Cookie | 在 3.15 的代理里给每个转发的响应加上 `set-cookie: probe=1; Path=/`，并用 `console.log(req.method, req.url, req.headers.cookie ?? '(none)')` 打印每个请求，然后在 App 里经代理地址浏览总览、告警，停在总览上等实时推送连上 | 每一行都是 `(none)`，包括 `/api/v1/stream` | 未验证 |

## 24. 前台通知、「查看并确认」操作与点击跳转（p4-04 Task 7）

本机已经验证过的（Jest，所有原生模块都是替身，没有联系过 APNs、FCM 或中继，不必重做）：
- 只读推送里的 `hub`、`alert_id`、`event`、`severity` 四个键，iOS 从 `trigger.payload`（与 `aps` 平级）读，安卓从 FCM 的 `data` 读，本地通知从 `content.data` 读。`hub` 必须是 32 位小写十六进制，`alert_id` 必须是安全范围内的正整数，`event` 必须是服务端会发的事件之一，否则按缺失处理；没有有效 `hub` 的推送点了也什么都不做。通知标题和正文 App 从不读取，由系统按纯文本显示，App 不打开推送里的任何链接（P4-d）。
- 前台收到的推送照常显示横幅并留在通知列表里；`info` 不响铃，不设角标。iOS 没有 `severity` 时按 `interruption-level` 推断（`time-sensitive` → 严重，`active` → 警告，`passive` → 信息）。推送所属的服务端没有在本 App 中登录（已移除或已退出）时，前台不显示这条推送（后台由系统显示，App 管不到）；冷启动时先等服务端列表读完再判断，不会因为列表还没读出来就把推送当成未知服务端的。
- App 锁遮挡时前台横幅照常显示。通知里显示什么由推送的隐私设置决定（完整内容 `full` 或通用提示 `generic`），不由 App 锁决定：App 在后台时，同样的文字本来就会出现在系统锁屏上。要在锁屏和横幅上隐藏告警内容，把推送隐私设为通用提示（`generic`）。
- 「查看并确认」按钮（分类 `OVP_ALERT_FIRED`，动作 `ack`）只在至少一个已登录服务端的角色能确认（operator 及以上）时注册。按下后**不会**在后台提交确认（P4-s）：中继不做认证，拿到推送令牌的人可以伪造一条写着任意文字、指向本 App 中任一服务端和任一告警 ID 的推送。按钮只打开 App；解锁后切换到推送所属的服务端，打开该告警的详情页（`/alert/<id>?review=ack`），页面用 `GET /api/v1/alerts/{id}` 向这个服务端取回告警本身，显示服务端记录的、按当前语言生成的告警文字，并在顶部提示「确认 <服务端名> 上的这条告警？」；只有用户在页面上点「确认」才发出 `POST /api/v1/alerts/{id}/ack`。告警已被确认或已恢复时只显示这一点，不提供确认；viewer 只看到「只有操作员和管理员可以确认告警」。提示和确认按钮只基于打开这个页面之后完成的那次 `GET` 的回答：列表里的副本、从磁盘恢复的副本（包括页面打开之后才恢复完的）、被实时推送就地更新过的旧副本，以及刷新失败后留下的副本，都不显示提示和按钮；页面停留期间切换到其他服务端后，这个页面也不再提示或提供确认。推送里的文字从不用作确认依据。
- 点通知时切换到对应服务端并打开 `/alert/<id>`（P4-f）；没有告警 ID 的推送（测试、安全事件）打开告警列表。处理点击前先等服务端列表读完，再等 App 锁的遮挡消失：锁住时点的通知解锁后才跳转；锁住时点了多条，只打开最后一条。服务端已移除或已退出时只提示原因，不跳转；锁住期间被移除的同样如此。
- `ovp://open-alert?hub=<实例 ID>&alert=<ID>`（实时活动用）走同一套规则：App 锁遮挡时不切换服务端、不跳转，解锁后才切换并打开；告警 ID 无效时打开告警列表；未知或已退出的服务端回到起始页。
- 处理通知点击的代码不发任何请求，也不写任何日志：推送内容和错误都不打印，推送令牌根本不经过它。

下面各行需要 p4-04 Task 10（在根布局里装上通知处理器和点击监听）以及真实的推送条件：Firebase 项目、Apple 付费开发者账号和推送中继，v0.6.0 都不准备（用户决定 3、P4-c）。没有这些条件的行写「未验证」和原因。不要把推送令牌或通知内容贴进本文件、issue 或截图。App 锁只在冷启动后、或离开 App 超过 5 分钟后回来时重新锁上（第 17 节）；下面写「先出现 App 的锁屏」的行，都要先满足这个条件（例如先从最近任务里划掉 App），否则 App 直接显示内容是正确的。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 24.1 | 前台显示 | 第 22.4 行的条件下，App 停在总览页时依次触发 info、warning、critical 告警 | 三条都以横幅出现并留在通知列表；info 不响，另外两条响；App 图标没有角标 | 未验证（无 Firebase、无中继） |
| 24.2 | 纯文本、不开链接 | 隐私设为「完整内容」，让告警标题包含 `<b>粗体</b> https://example.com`（例如给设备起这样的名字），触发告警 | 通知原样显示尖括号和网址文字，不加粗、不成为链接；点通知只打开 App 的告警页，不打开浏览器 | 未验证（无 Firebase、无中继） |
| 24.3 | 点通知打开告警 | App 在前台、在后台、被从最近任务里划掉各做一次；添加两个服务端，让当前服务端之外的那个触发告警 | 每次都切换到发出告警的服务端并打开该告警的详情页；划掉后的冷启动也能打开 | 未验证（无 Firebase、无中继） |
| 24.4 | 没有告警 ID 的推送 | 在网页面板的 App 渠道上点「发送测试」，点收到的通知 | 切换到该服务端并打开告警列表 | 未验证（无 Firebase、无中继） |
| 24.5 | App 锁住时点通知 | 开启第 17 节的 App 锁；冷启动后（或离开超过 5 分钟后）点一条告警通知；再锁一次，连续点两条不同告警的通知 | 先出现 App 的锁屏，解锁之前看不到告警；解锁后才打开该告警；连点两条时只打开后点的那条 | 未验证（无 Firebase、无中继） |
| 24.6 | iOS「查看并确认」 | 需要 Mac 和付费账号（第 22.7 行的构建），operator 账号，开启 App 锁；冷启动后锁上 iPhone，长按告警通知，点「查看并确认」 | 系统先要求解锁 iPhone；随后 App 打开到 App 锁的锁屏。此时网页面板里该告警**仍未**确认。解锁 App 后打开该告警，顶部提示「确认 <服务端名> 上的这条告警？」，内容是服务端记录的告警（与网页面板一致）；点「确认」之后面板才显示已确认，审计日志有这次确认 | 未验证（无 Mac、无付费账号） |
| 24.7 | 已确认、已恢复与 viewer | 同 24.6：先在网页上确认该告警再点通知的「查看并确认」；再对一条已恢复的告警做一次；再用只有 viewer 账号的服务端做一次（另加一个 operator 服务端，按钮才会出现） | 已确认的提示「这条告警已由 <用户> 确认。」、已恢复的提示「这条告警已经恢复，无需确认。」，都没有确认按钮；viewer 只看到「只有操作员和管理员可以确认告警」；三种情况都不发确认请求。只有 viewer 服务端时通知没有「查看并确认」按钮 | 未验证（无 Mac、无付费账号） |
| 24.8 | 伪造的推送不能确认告警 | 需要 24.6 的条件，加上自己的推送中继：用 `curl` 向中继的 `POST /v1/push` 发一条推送，令牌用 22.5 那台手机的令牌（只在本机终端里用，不要记录），`data` 写成 `{"hub":"<服务端 A 的实例 ID>","event":"fired","alert_id":"<A 上一条未确认告警的 ID>"}`，标题写一段与该告警无关的文字；点「查看并确认」后不确认，直接返回 | 通知显示伪造的文字；App 打开后显示的是服务端 A 上这条告警的真实内容，不是通知里的文字；不点「确认」时面板里该告警仍未确认 | 未验证（无 Mac、无付费账号、无中继） |
| 24.9 | 安卓没有「查看并确认」按钮 | 第 22.4 行的条件下，App 在后台时触发告警 | FCM 通知消息在后台由系统直接显示，没有按钮（库事实 D24）；点通知照 24.3 打开告警 | 未验证（无 Firebase、无中继） |
| 24.10 | 已移除或已退出的服务端 | 服务端离线时按 18.5 移除它（吊销失败，服务端仍保留这台手机的推送令牌），恢复服务端后触发告警，App 在后台时点通知；App 在前台时再触发一次；再在第 18 节退出该服务端后重做一次 | 移除的提示「这条通知来自一个未在本 App 中添加的服务端。」，退出的提示「你已退出发出这条通知的服务端。重新登录该服务端后才能打开。」，都不跳转、不确认；App 在前台时这个服务端的推送不显示横幅 | 未验证（无 Firebase、无中继） |
| 24.11 | 实时活动深链 | 用第 1.2 行的开发构建，`adb shell am start -a android.intent.action.VIEW -d "ovp://open-alert?hub=<服务端实例 ID>&alert=<告警 ID>" com.tsix2019.omniviewplus`（实例 ID 用第 22.5 行面板里的 `hub.id`）；再用一个不存在的实例 ID；再开启 App 锁、从最近任务里划掉 App 后重做第一条 | 第一条切换到该服务端并打开告警；不存在的实例 ID 回到起始页；锁住时先出现锁屏，解锁后才切换并打开 | 未验证 |
| 24.12 | 锁住时的前台横幅 | 推送隐私为完整内容（`full`）时开启 App 锁，App 停在锁屏上时触发告警；再把隐私改为通用提示（`generic`）重做 | 第一次横幅显示告警标题（与 App 在后台时系统锁屏上显示的相同）；第二次只显示通用提示，没有告警内容 | 未验证（无 Firebase、无中继） |
| 24.13 | 不写日志 | 24.3、24.6 之后 `adb logcat -d \| grep -i -e ovp -e alert_id`（iPhone 用 Console.app） | 日志里没有推送令牌、告警标题或正文 | 未验证（无 Firebase、无中继） |

## 25. 小组件的数据与刷新（p4-04 Task 8）

本机已经验证过的（Jest，原生模块和网络都是替身，没有联系过任何服务端，不必重做）：
- 小组件的数据只用小组件令牌（`ovp_wgt_`）请求 `GET /api/v1/mobile/summary`（最多 4 台设备）。不是合法小组件令牌的值（包括手机令牌）根本不发出；手机令牌只在 App 自己的请求里用。
- 交给小组件的只有它显示的内容：服务端名称、在线／离线／告警数、所选设备的名称和 CPU、内存、磁盘百分比、最高级别告警的标题和级别、数据时间，以及已经翻译好的文字。没有任何令牌、服务端地址、设备或告警 ID、IP 地址和探测配置；摘要里多出的字段一律丢弃，文字去掉控制字符并截短。
- 不把小组件令牌交给小组件扩展：小组件自己不联网（`expo-widgets` 的限制），只读 App 写进共享存储（iOS 的 App Group `group.com.tsix2019.omniviewplus`，安卓的 SharedPreferences `expo.modules.widgets`）的显示内容。
- 摘要返回 401 时三个小组件都显示「请打开 App 重新登录」并结束严重告警常驻；网络错误时保留上一次的内容。
- 小组件显示的服务端被移除、退出、换了用户或在同一地址重装（实例 ID 变化）时，立即用不含数据的占位内容覆盖，再重新拉取；移除、换用户、重装时同时忘掉为它选的设备。加载中途换了服务端，旧的结果直接丢弃。
- 推送「通知内容」设为「通用」时，告警小组件不显示告警标题和服务端名称（标题位置改为「打开 App 查看详情」），严重告警常驻也不显示告警标题和服务端名称。偏好读完之前一律按「通用」处理；所有刷新（启动、回到前台、后台任务、服务端变化）都先等服务端列表、偏好和推送状态读完。
- 在 App 里改「通知内容」、「严重告警常驻」开关、语言或设备选择时，立即用内存里最近一次的摘要重画小组件和常驻通知，不需要联网；内存里没有摘要而又改成「通用」时，先用不含数据的占位内容覆盖并结束常驻，再联网刷新。
- App 启动时读出已保存的服务端列表不算「换了服务端」：不会覆盖上一次的内容，也不会结束常驻；启动后的刷新失败时保留上一次的内容。
- 设备小组件区分三种状态（服务端摘要的 `status`，与总览相同）：在线显示数字，离线显示「离线」，从未连接过的显示「未连接」。
- 小组件的共享存储文件 `expo.modules.widgets.xml` 不进入安卓云备份和设备间迁移（与安全存储一样被排除）。
- 摘要请求以 `redirect: 'error'` 发出。Jest 只核对了这个选项确实传给了请求；真机上遇到重定向是否直接失败、令牌是否不会跟着发往别处，见 25.13（未验证）。
- 刷新节流：同样的内容 30 秒内最多请求一次，期间的请求在 30 秒后补一次；显示的服务端、设备、语言或隐私设置变化时立即刷新。后台任务只在需要时注册（`widgetRefreshWanted`）：设置里的「Update widgets in the background」（中文「在后台更新小组件」，默认关闭）打开，或严重告警常驻能显示（推送开着、常驻开关开着、已登录的服务端 `push_available` 为真）。两者都不满足时不注册，旧版本留下的注册也会被注销；开关或这些条件变化时立即注册或注销。注册后大约每 15 分钟一次（系统决定实际间隔）。

下面各行需要 p4-04 Task 9（小组件和实时活动的布局、平台注册）与 Task 10（在 App 生命周期里调用刷新、按需注册后台任务、启动 `watchWidgets`，见第 28 节）。严重告警常驻还需要推送中继（`push_available` 为真且本机已注册推送），v0.6.0 不准备（用户决定 3、P4-c）。不要把令牌贴进本文件或截图。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 25.1 | 三个小组件显示数据 | 第 1.2 行的开发构建，添加一个服务端，在「通知」设置里选两台设备；回到桌面添加「状态」「设备」「告警」三个小组件（小、中尺寸各一次） | 数字与总览页一致（从未连接过的设备不算在线也不算离线）；设备小组件显示所选设备的 CPU、内存、磁盘；告警小组件显示最高级别的进行中告警；都显示「更新于 HH:mm」；文字跟随 App 语言。另选一台从未连接过的设备（在面板新建设备但不装采集端）：设备小组件里它显示「未连接」，不是「离线」，状态小组件的离线数不含它 | 未验证 |
| 25.2 | 前台刷新 | 在网页面板让一台设备离线，回到 App 再回桌面 | 小组件在回到 App 后更新为新的离线数 | 未验证 |
| 25.3 | 后台刷新 | 先在「通知」设置最下面的「Home screen widgets」页打开「Update widgets in the background」（默认关闭，不打开就没有后台刷新，见 33.3）；App 不打开，等 15 分钟以上（安卓可用 `adb shell cmd jobscheduler run -f com.tsix2019.omniviewplus <job id>` 或 Android Studio 的 Background Task Inspector 立即触发；iOS 需要 Mac，在 Xcode 里模拟 BGTask） | 小组件的数据时间前进，数据与面板一致；手机锁屏（解锁过一次之后）时也能刷新 | 未验证 |
| 25.4 | 吊销后要求重新登录 | 在网页面板吊销这台手机，等后台刷新或回到 App 一次 | 三个小组件都显示「请打开 App 重新登录」，不再显示任何数字或设备 | 未验证 |
| 25.5 | 移除、退出、换用户后立即清空 | 分别做：按 18.5 移除小组件显示的服务端（只有这一个服务端）；退出它；在同一地址用另一个用户重新配对。每次做完立刻回到桌面看，再开飞行模式重做一次 | 移除后显示「请打开 App 添加服务端」，退出后显示「请打开 App 重新登录」，换用户后先显示「正在等待数据」再显示新用户的数据；飞行模式下也不会再出现旧服务端或旧用户的数据；换用户后设备小组件要求重新选择设备 | 未验证 |
| 25.6 | 共享存储里没有令牌 | 安卓：25.1 之后 `adb shell run-as com.tsix2019.omniviewplus cat shared_prefs/expo.modules.widgets.xml`。iOS 需要 Mac：在 Xcode 的 Devices 窗口下载 App 容器，看 App Group 的 `Library/Preferences/group.com.tsix2019.omniviewplus.plist` | 只有显示用的文字和数字；没有 `ovp_mob_`、`ovp_wgt_`、服务端地址、IP 地址 | 未验证 |
| 25.7 | 隐藏通知内容 | 有进行中的告警时先开飞行模式，再在「通知」设置里把通知内容设为「通用」，直接回桌面（不再回 App）；有严重告警时再看锁屏。然后关飞行模式改回「完整」 | 飞行模式下改完立即生效：告警小组件只显示数量和级别，标题位置显示「打开 App 查看详情」，不显示服务端名称；常驻通知或实时活动不显示告警标题和服务端名称。改回「完整」后标题回来 | 未验证（常驻部分无中继） |
| 25.8 | 设备被删除 | 删除设备小组件选中的全部设备（网页面板），等一次刷新 | 设备小组件显示「请在 App 中选择设备」 | 未验证 |
| 25.9 | 严重告警常驻 | 第 22.4 行的条件下（推送可用、已注册），打开「严重告警常驻」，触发一条 critical 告警后回到 App；再让它恢复 | 安卓出现一条常驻通知、iOS 出现实时活动，内容是告警标题和服务端；点它打开该告警；恢复后下一次刷新时消失。没有中继时这一项不出现 | 未验证（无 Firebase、无中继） |
| 25.10 | 刷新节流 | 用 Android Studio 的 Network Inspector 看请求；在 10 秒内反复切到桌面再回到 App 五次 | 发往 `/api/v1/mobile/summary` 的请求 30 秒内最多一次，之后最多再补一次；请求头的令牌以 `ovp_wgt_` 开头（只看前缀，不要截图完整令牌） | 未验证 |
| 25.11 | 启动不清空 | 25.1 之后开飞行模式，从最近任务里划掉 App 再打开，回桌面 | 小组件仍是上一次的数据和时间，没有变成「正在等待数据」；常驻通知或实时活动没有消失 | 未验证 |
| 25.12 | 不随设备迁移 | 安卓 12 及以上，25.1 之后：按 11.3 的第 1–5 步做一次模拟的设备间迁移（本地传输加 `is_device_transfer=true`；只用 `bmgr backupnow` 不够，`allowBackup="false"` 时普通备份本来就什么都不带，看不出规则是否生效），重新安装后先不打开 App，看桌面上的小组件；可调试的构建再用 `adb shell run-as com.tsix2019.omniviewplus ls shared_prefs/` 看文件列表；最后按 11.3 第 7 步收尾。也可以真的做一次设备间迁移 | 没有 `expo.modules.widgets.xml`；小组件先显示「请打开 App 添加服务端」。第 4 步若提示「Backup is not allowed」，把原文记下，这时本行说明不了迁移规则，结果写「未验证」和原因 | 未验证 |
| 25.13 | 重定向不带走令牌 | 在开发服务端前放一个反向代理，把 `/api/v1/mobile/summary` 以 302 重定向到另一台自己控制的主机（例如 Caddy 的 `redir`），App 连接代理地址；回到 App 一次，再回桌面 | 小组件保留上一次的内容（按网络错误处理）；另一台主机的访问日志里没有这次请求，或请求里没有 `Authorization` 头 | 未验证 |

## 26. 关于页与联系作者（p4-04 Task 12）

本机已经验证过的（Jest，路由、剪贴板和原生模块都是替身，没有联系过 GitHub，不必重做）：
- 设置页最后一节是「关于」，点进 `/settings/about`。
- `direct` 渠道的「关于」页有 App 版本、构建渠道、当前服务端版本（没有服务端或已退出时显示「无服务端」）、上次检查看到的最新版本、「检查更新」、每天自动检查的开关和下载镜像，以及联系作者、GitHub 源代码、问题反馈、官网、开源许可、隐私政策。中文界面打开官网的中文页（`/zh/`）。
- `store` 渠道（`features.inAppUpdate`、`features.donateLinks` 为假）没有更新区块、发布页链接和赞助链接；商店地址还是空的，所以也没有「前往商店」。联系作者仍在。赞助链接和发布页链接只经 `donateLinksFor(features)`、`releasesUrlFor(features)` 取得。
- 「下载并安装」只出现在检查结果是带 APK 的新版本时，并且只把检查得到的那个版本交给安装流程；iOS 和不能安装的构建只有「打开发布页」。检查结果为「没有发布密钥」（no_key）时显示提示和「打开发布页」（发布列表），没有安装按钮。安装进行中显示阶段，失败时显示原因、发布页链接和「重试」（重试的仍是检查得到的那个版本）。`useUpdater` 自己也只安装它最近一次检查得到的那个 APK 版本（同一个对象），检查之前、复制或伪造的版本、后来的检查没有给出 APK 时一律拒绝（Fix round 1）。
- 下载镜像只在 `isValidMirror` 通过时保存（去掉首尾空格）：带用户名密码、查询参数或片段的地址显示错误、不保存；清空后保存为空。输入框还没失去焦点就离开页面（返回）时，合法的修改也会保存（Fix round 1）。
- 联系作者：收件人只有 `src/config/meta.ts` 里的项目邮箱，主题 `[OmniViewPlus App] `，正文只有 App 版本与渠道、系统与版本、设备型号三行，这三行先显示在「联系作者」下面。正文和链接里没有服务端地址、用户名、令牌或监控数据。邮件 App 打不开（`Linking` 拒绝）时复制邮箱地址并提示；连复制也失败时提示里写出邮箱地址。不会自动发送任何东西。提示框要等 App 锁不再遮挡时才弹出。
- 「已是最新版本」「有新版本」这两种结果用读屏播报一次（App 锁遮挡时不播报）；打开页面时已有的结果和安装器返回后重新显示的结果不播报。失败由红色提示框的实时区域读出（Fix round 1）。

下面各行需要第 1.2 行的开发构建（store 渠道按第 21 节的做法构建）。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 26.1 | 打开「关于」页 | 设置 → 最后一节「关于」 → 点「关于」，再点返回 | 页头标题是「关于」，返回回到设置页；英文界面下标题和行文字都是 `About`（Task 13 的 Maestro 用它） | 未验证 |
| 26.2 | direct 渠道的页面内容 | 以 `OVP_VERSION=0.6.0` 构建，添加一个服务端后打开「关于」页；再移除服务端后打开 | App 版本 `0.6.0`、渠道「直接下载」、服务端版本与网页面板一致；有「更新」区块和「检查更新」；「联系作者」下面显示 `App: 0.6.0 (direct) · System: Android API <n> · Device: <型号>`。没有服务端时服务端版本显示「无服务端」 | 未验证 |
| 26.3 | 联系作者 | 装有邮件 App（例如 Gmail）时点「联系作者」 | 打开写信界面：收件人 `tsix2019@gmail.com`，主题 `[OmniViewPlus App] `，正文只有 26.2 显示的三行（`App:`、`System:`、`Device:`），没有服务端地址、用户名或令牌；不点发送就什么都不发出 | 未验证 |
| 26.4 | 没有邮件 App | 在没有邮件 App 的模拟器上（或先停用所有邮件 App）点「联系作者」，再在任意输入框里粘贴 | App 弹出「没有找到邮件 App，已复制邮箱地址 tsix2019@gmail.com。」；粘贴出来的只有这个地址 | 未验证 |
| 26.5 | 外部链接 | 依次点 GitHub 源代码、问题反馈、官网、开源许可、隐私政策；切换到中文界面再点官网和隐私政策 | 都在系统浏览器里打开对应页面：仓库首页、Issues、官网首页、`LICENSE`、隐私政策页；中文界面打开 `/zh/` 下的页面。隐私政策页要等 Task 15 的官网页面发布后才存在，之前是 404 | 未验证 |
| 26.6 | 下载镜像 | 在镜像框输入 `https://user:pw@mirror.example.com/`，点键盘的完成，离开页面再回来；再输入 ` https://mirror.example.com/ `（前后带空格）并点完成，冷启动后再打开；最后输入 `https://mirror2.example.com/`，不点完成、直接点左上角返回，再进「关于」页 | 第一次显示红色错误，回来后框里仍是之前保存的值；第二次没有错误，冷启动后框里是去掉空格的地址；返回后再进来框里是 `https://mirror2.example.com/` | 未验证 |
| 26.7 | 没有发布密钥时去发布页 | 接 23.1：在「这个构建没有发布密钥」的提示下点「打开发布页」 | 系统浏览器打开 `https://github.com/tsix2019/omniviewplus/releases` | 未验证 |
| 26.8 | 自动检查开关 | 关掉「启动时每天自动检查一次」，冷启动后再打开「关于」页 | 开关仍是关；配合 23.13 确认冷启动不再请求 | 未验证 |
| 26.9 | store 渠道 | `OVP_CHANNEL=store` 构建，打开「关于」页 | 渠道显示「应用商店」；没有「更新」区块、「检查更新」、「打开发布页」、「前往商店」和「赞助项目」；「联系作者」和其余链接都在，邮件正文里写 `(store)` | 未验证 |
| 26.10 | 读屏与深色模式 | 开 TalkBack 浏览整页；切到深色模式和中文界面再看一遍；开着 TalkBack 点「检查更新」 | 「更新」「赞助项目」读作标题；开关读出「启动时每天自动检查一次」；镜像框读出标签、说明和错误；深色模式下文字可读，中文文案没有被截断；检查完成后读出「已是最新版本。」或「有新版本 x.y.z。」 | 未验证 |
| 26.11 | iOS | 需要 Mac：按 1.7 运行，打开「关于」页并点「联系作者」；在没有设置邮件账户的模拟器上再点一次 | 页面只有「打开发布页」类的入口（见 23.12）；有邮件账户时打开写信界面，内容同 26.3；没有时显示已复制地址的提示 | 未验证（无 Mac） |
| 26.12 | 安装失败后重试 | 接 23.10：下载中断显示下载失败后，关闭飞行模式，点「重试」 | 重新下载同一个版本，走到 23.4 的安装器；不需要再点「检查更新」 | 未验证 |

## 27. 小组件与实时活动的显示（p4-04 Task 9）

本机已经验证过的（Jest，原生模块是替身，不必重做）：
- 三个小组件各有一份 iOS（SwiftUI）和安卓（Glance）布局，名称 `OvpStatus`、`OvpDevices`、`OvpAlert` 与 `app.config.ts` 一致；iOS 另有实时活动 `OvpAlertActivity`。
- 测试按小组件运行时的方式执行布局：只提供 Expo UI 的组件和修饰符，布局引用函数外的任何东西都会报错。另外在本机用 `expo-widgets` 自带的 `scripts/build-layout-registry.mjs`（`expo export:embed`，只打包，不编译）为安卓和 iOS 各生成了一次布局注册表，三个布局用占位内容执行正常。
- 非正常状态（未登录、没有服务端、没有选设备、等待数据）只显示服务端名称和一句提示；服务端名称为空时（没有服务端、通知内容设为「通用」）不显示那一行。
- 设备小组件：在线设备显示 CPU、内存、磁盘（名称绿色），离线显示「离线」（红色），从未连接过的显示「未连接」（灰色）。iOS 小尺寸只显示第一台设备，中尺寸每台一行；同名设备各占一行。
- 告警小组件和实时活动在通知内容为「通用」时不显示服务端名称。
- 安卓小组件按系统深浅色画背景（浅色 `#FFFFFF`、深色 `#1C1C1E`）和文字颜色；iOS 小组件用系统背景色（`containerBackground`，iOS 17 要求），文字用系统颜色。状态小组件的三列按内容宽度排开，iOS 小尺寸的标签最多缩小到 70%。
- 实时活动只在 App 位于前台时启动；同一条告警再次显示时原地更新，不会出现第二个。另一条告警：前台时换成新的实时活动（点击打开新告警）；后台时原地显示新内容，回到前台后再换成新的。App 重启后第一次在前台显示时，会把重启前留下的实时活动换一次（不知道它的链接指向哪条告警）。实时活动的内容只有服务端名称、标题、级别文字和触发时间，没有告警键、服务端实例 ID 或告警 ID（这些只在 App 内存里）。
- 安卓常驻通知始终用同一个标识 `ovp-ongoing-alert`（原地替换），渠道 `ovp_ongoing`（低重要性），不能划掉，点击后不消失；附带的数据只有 `hub`、`alert_id` 和 `event=ongoing`，点击走与推送相同的处理。
- 显示和结束按调用顺序执行，结束不会漏掉正在启动的实时活动或正在发出的通知；启动失败（例如用户关掉了实时活动）只影响这一次。

下面各行需要第 1.2 行的开发构建和第 25 节的数据（25.1 选好设备）。实时活动和常驻通知还需要推送可用并已注册（第 22.4 行，需要 Firebase 和推送中继，v0.6.0 不准备，用户决定 3）；iOS 的实时活动另外需要 Mac 和以 `OVP_IOS_PUSH=1` 构建、带推送描述文件签名的包（第 22.7 行，P4-r）。不要把令牌贴进本文件或截图。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 27.1 | 安卓各尺寸 | 添加三个小组件（状态、告警默认 2×2，设备默认 4×2），再把每个拖到最小和更大的尺寸 | 各尺寸下文字不重叠、不超出边框；状态小组件的第三个数字（告警中）不被截掉；设备行的名称过长时截断，指标一行显示完 | 未验证 |
| 27.2 | iOS 各尺寸 | 需要 Mac：按 1.7 运行，在模拟器主屏幕长按 → 编辑 → 添加小组件，三个小组件的小、中尺寸各加一个 | 都有背景（没有空白小组件）；状态小组件小尺寸的三列放得下，中尺寸数字更大；设备小组件小尺寸显示第一台设备的三项指标，中尺寸每台一行；告警小组件小尺寸标题最多三行、中尺寸最多两行 | 未验证（无 Mac） |
| 27.3 | 深浅色 | 安卓和 iOS 各自在系统设置里切换深色、浅色模式，回到桌面看三个小组件；iOS 18 及以上另试一次「着色」图标外观 | 深色时背景深、文字浅，浅色时相反，灰色的标签和时间在两种模式下都看得清；红、橙、绿三种状态色不变；着色外观下文字仍可读 | 未验证 |
| 27.4 | 中文与英文文字长度 | App 语言分别设为中文和英文，看三个小组件的小、中尺寸；再让四台设备都在线（设备小组件中尺寸），并在面板把一台设备改成很长的名称；再做 25.5 看「正在等待数据，请打开 App 刷新」与英文 `Waiting for data. Open the app to refresh` | 「在线」「离线」「告警中」、`Online`、`Offline`、`Firing` 各占一行，不截断；「CPU 12%  内存 48%  磁盘 71%」及其英文一行显示完；长设备名被截断而不挤掉指标；提示文字最多三行，完整可读；「严重 · 2 条告警」一行显示完 | 未验证 |
| 27.5 | 状态与隐藏内容 | 依次做 25.4（吊销）、25.5（移除、换用户）、25.7（通知内容设为「通用」），每次回桌面看三个小组件 | 吊销后三个都是服务端名称加「请打开 App 重新登录」；移除后只有「请打开 App 添加服务端」，没有空白的服务端名称行；「通用」时告警小组件只有「严重 · N 条告警」和「打开 App 查看详情」，没有服务端名称，也没有空行 | 未验证 |
| 27.6 | 首次添加前的占位 | 新装 App 后不打开，直接在桌面小组件列表里看三个小组件的预览并添加一个 | 显示英文占位 `OmniViewPlus` 和 `Open the app to add a server`（小组件扩展没有语言包，已知限制）；打开 App 后第一次刷新换成当前语言 | 未验证 |
| 27.7 | 实时活动：锁屏 | 第 22.7 行的 iOS 构建，推送已注册、「严重告警常驻」打开；App 在前台时触发一条 critical 告警，然后锁屏；再进入息屏常亮（支持的机型） | 锁屏出现一张卡片：红色警告图标、告警标题（最多两行）、「严重 · 服务端名称」和从触发时刻开始计时的时钟；深浅色锁屏都可读；息屏常亮时图标变白 | 未验证（无 Mac、无付费账号、无中继） |
| 27.8 | 实时活动：灵动岛 | 27.7 的条件，在带灵动岛的 iPhone（或 iPhone 15 及以上的模拟器）上解锁回到桌面；再打开另一个有实时活动的 App；长按灵动岛 | 紧凑样式左边是警告图标、右边是计时；与其他实时活动并存时只剩图标；长按展开后有图标、计时、告警标题和服务端名称 | 未验证（无 Mac、无付费账号、无中继） |
| 27.9 | 实时活动：更新与切换 | 27.7 之后：1. 在 App 里把通知内容改为「通用」再改回「完整」；2. App 在前台时让另一条 critical 告警成为最高级别（例如先恢复第一条）；3. App 在后台时重做第 2 步，过一会儿回到 App；4. 从最近任务里划掉 App 再打开；每一步之后点一次实时活动 | 1. 原地变成「严重告警」且没有服务端名称，改回后恢复，始终只有一个实时活动；2. 换成新告警，点击打开新告警；3. 后台时卡片原地显示新告警，回到 App 后换成新的实时活动，之后点击打开新告警；4. 重新打开后实时活动消失又出现一次，仍是同一条告警 | 未验证（无 Mac、无付费账号、无中继） |
| 27.10 | 实时活动：条件不具备时 | 默认构建（没有 `OVP_IOS_PUSH`）触发 critical 告警；另做一次：在 iOS「设置 → OmniViewPlus」里关掉「实时活动」，用 27.7 的构建触发 critical 告警 | 两种情况都不出现实时活动，App 不崩溃，小组件照常刷新（P4-r） | 未验证（无 Mac） |
| 27.11 | 安卓常驻通知 | 第 22.4 行的条件下，打开「严重告警常驻」，App 在前台时触发 critical 告警；看通知栏，试着划掉它；点它；在 App 里把通知内容改为「通用」再改回；最后让告警恢复，回到 App | 通知栏出现一条「持续中的严重告警」渠道的通知（不响铃、不弹横幅），标题是告警标题、内容是「<服务端名称> 上有严重告警」；划不掉；点击打开该告警，通知不消失；改为「通用」时原地变成「严重告警」「打开 App 查看详情」，始终只有一条；深浅色和中文下文字完整；恢复后下一次刷新时消失 | 未验证（无 Firebase、无中继） |
| 27.12 | 安卓常驻：没有通知权限 | 27.11 的条件，在系统设置里关掉本 App 的通知（或只关「持续中的严重告警」渠道），再触发 critical 告警 | 不出现通知，App 不崩溃，小组件照常刷新 | 未验证（无 Firebase、无中继） |

## 28. 应用服务装配（p4-04 Task 10）

本机已经验证过的（Jest，通知、后台任务、路由和网络都是替身，不必重做）：
- 通知处理器和小组件后台任务在模块加载时注册：App 的入口改为 `mobile/index.ts`（`package.json` 的 `main`），它先导入 `src/services/register.ts`，再导入 `expo-router/entry`；根布局也导入一次。没有界面的后台启动只加载代码、不渲染任何页面，所以根布局不会执行；TaskManager 遇到没有定义的任务会把它注销。用 `expo export --platform android --no-bytecode` 打包后核对过：入口模块先执行注册，再执行 Expo Router 的入口。
- 根布局在服务端列表、偏好和 App 锁镜像读完之前不挂载服务组件 `AppServices`（它不画任何东西），之后才：注册推送（不弹权限框）、按需注册或注销后台任务（`watchWidgetRefreshTask`，见 33.3）、刷新小组件、启动小组件监视（`watchWidgets`，只启动一次，卸载时停止）、按每天一次的规则检查更新（同时清理上次留下的 APK）。每个调用都带 `.catch`，一个失败不影响其他。
- 回到前台时刷新小组件（不改动 TanStack 的 `focusManager`）。前台收到推送时，只对本 App 中已登录的服务端：让它的缓存查询失效，并刷新小组件；App 自己的常驻通知（`event=ongoing`）不触发刷新，否则重画常驻通知会再次触发自己。
- 前台显示规则：App 自己的常驻通知留在通知列表里，但不弹横幅、不响铃。
- 通知点击：监听器先注册，再读取「最后一次点击」，同一次点击从两条路径各到一次（同一条通知、同一个时间、同一个动作，10 秒内）时只处理一次；同一条路径来的每次点击都处理，所以连续点两次常驻通知会打开两次。处理后清除「最后一次点击」。根导航的状态还没有 key 时点击先排队，有了之后按顺序处理；在 expo-router 58 里根导航在第一次渲染前就已建好，这一步通常不会真的等待，冷启动点击能打开靠的是 `handleNotificationResponse` 本身是异步的（第 28.4 行）。之后的跳转和提示仍由 `handleNotificationResponse` 等 App 锁的遮挡消失后才进行（第 24 节）。
- 「查看并确认」分类和安卓三个渠道的名称在语言变化时重新注册；按钮只在至少一个已登录服务端的角色能确认时出现，角色变化、退出或重新登录后立即更新。
- 推送重新注册的节流（每次 `PUT /api/v1/mobile/push` 服务端都写一条审计记录）：启动时的重新注册 10 分钟内最多一次；通知设置页询问中继（`requestPushAvailability`，供 Task 11 使用）1 分钟内最多一次；推送开着时一次重新注册也算一次询问，询问也算一次重新注册；但只有确实向服务端发出了请求时才算询问过（例如令牌读取失败、什么都没发时，通知设置页仍会再问）。读取推送令牌本身会触发令牌监听器，所以监听器收到的第一个令牌当作刚注册过的那个，只有令牌变化时才立即（不受节流）重新注册。新令牌没有送到全部服务端时（请求失败或服务端报错），之后回到前台或启动时再发，间隔从 1 分钟起每次失败加倍，最长 10 分钟；推送关闭后不再重发。用户的操作（打开、关闭推送，改通知偏好）和新会话（`notePushSession`）不节流。
- 新增服务端时不再向所有服务端重新注册（`notePushSession` 只注册新的那个）；移除服务端时忘掉它的推送注册结果（等推送状态读完再删，避免被读出的旧值覆盖）和小组件设备。

下面各行需要第 1.2 行的开发构建；推送相关的行还需要第 22.4 行的条件（Firebase 和推送中继，v0.6.0 不准备，用户决定 3、P4-c）。每天一次的检查更新见 23.13，关闭推送后重启重试见 22.12，这里不再重复。不要把令牌贴进本文件或截图。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 28.1 | 安卓后台任务在无界面启动时已定义 | 添加服务端并打开一次 App，然后从最近任务里划掉；`adb shell dumpsys jobscheduler \| grep -A3 com.tsix2019.omniviewplus` 找到 WorkManager 的任务，用 `adb shell cmd jobscheduler run -f com.tsix2019.omniviewplus <job id>` 立即运行；运行前后 `adb logcat -d \| grep -i -e TaskManager -e ovp-widget-refresh` | 日志里没有 `was requested but looks like it is not defined` 或 `defined after the JavaScript bundle finished loading`；小组件的数据时间前进；再次 `dumpsys jobscheduler` 时任务仍在（没有被注销） | 未验证 |
| 28.2 | 打开开关后注册了后台任务 | 新装 App，添加服务端，在「Home screen widgets」页打开「Update widgets in the background」，回到 App 正常使用一次；`adb shell dumpsys jobscheduler \| grep -c com.tsix2019.omniviewplus` | 至少有一个本 App 的任务；`adb logcat -d` 里没有 `Task 'ovp-widget-refresh' is not defined` 或红屏错误 | 未验证 |
| 28.3 | iOS 后台任务 | 需要 Mac：按 1.7 运行，打开一次后切到后台；在 Xcode 调试器里暂停，执行 `e -l objc -- (void)[[BGTaskScheduler sharedScheduler] _simulateLaunchForTaskWithIdentifier:@"com.expo.modules.backgroundtask.processing"]`（标识以 prebuild 生成的 `Info.plist` 里的 `BGTaskSchedulerPermittedIdentifiers` 为准）后继续 | 控制台没有任务未定义的警告；小组件的数据时间前进 | 未验证（无 Mac） |
| 28.4 | 冷启动点通知只打开一次 | 关闭 App 锁；从最近任务里划掉 App 后点一条告警通知；在告警页点返回 | 打开该告警一次；返回后回到总览，不会再出现同一告警的第二页 | 未验证（无 Firebase、无中继） |
| 28.5 | 改语言后渠道名称跟着变 | 不需要推送：打开 App 一次，看「设置 → 应用 → OmniViewPlus → 通知」；回到 App 把语言从中文改为英文（或反过来），再看一次 | 第一次就有三个渠道（中文系统下为「告警」「严重告警」「持续中的严重告警」），没有弹出通知权限框；改语言后名称变为 `Alerts`、`Critical alerts`、`Ongoing critical alert` | 未验证 |
| 28.6 | 角色变化后「查看并确认」按钮 | 需要 Mac 和付费账号（第 22.7 行的构建）：只有一个 viewer 服务端时长按告警通知；在网页面板把该用户改为 operator，回到 App（等用户信息刷新）后再触发并长按一条；再退出该服务端 | 第一次没有按钮；改为 operator 后有「查看并确认」；退出后又没有 | 未验证（无 Mac、无付费账号） |
| 28.7 | 常驻通知不弹横幅 | 第 27.11 行的条件，App 停在前台时触发 critical 告警，再让它的内容变化（例如在 App 里改通知内容） | 常驻通知出现在通知栏，但没有横幅、没有声音；每次刷新原地更新，不会反复弹出 | 未验证（无 Firebase、无中继） |
| 28.8 | 推送注册不刷审计 | 第 22.4 行的条件，推送已开：冷启动 App；10 分钟内再进出通知设置页几次（需要 Task 11）；看网页面板的审计日志 | 冷启动后每个服务端一条 `mobile.push`；1 分钟内反复进出通知设置页不再增加；超过 1 分钟后再进一次最多每个服务端再加一条 | 未验证（无 Firebase、无中继） |
| 28.9 | 移除服务端后不再保留推送状态 | 推送已开，添加两个服务端，按 18.5 移除其中一个，冷启动后打开通知设置页 | 页面只列出剩下的服务端，没有已移除服务端的注册状态或错误 | 未验证（无 Firebase、无中继） |
| 28.10 | 新令牌在离线时到达 | 第 22.4 行的条件，推送已开：令牌轮换无法手动触发，只能在真机上长期观察；如果碰到，在飞行模式下让 App 拿到新令牌（例如清除 Google Play 服务数据后打开 App），然后关飞行模式，过 1 分钟以上把 App 切到后台再回来，看 22.5 的接口 | 回到前台后这台手机在各服务端上的令牌更新（`push_enabled` 仍为 `true`，告警推送照常到达）；不需要重启 App | 未验证（无 Firebase、无中继） |

## 29. 用户安装的 CA 与 FCM 自动初始化（决定 P4-t、P4-u）

本机已经验证过的（`expo prebuild` 与 Jest，不必重做）：
- `pnpm check:manifest` 核对两个渠道生成的安卓清单：`<application>` 引用 `@xml/ovp_network_security_config`；该文件只有一个 `<base-config>`，信任锚恰好是 `system` 和 `user` 两个证书库，没有按域名的规则、证书固定或 `debug-overrides`；`cleartextTrafficPermitted` 与清单里的 `android:usesCleartextTraffic` 相同，且仍为 `true`（明文规则不变：有网络安全配置时，安卓 7 起只看配置文件，不看清单里的这个属性）；模板的 debug 清单没有自己的网络安全配置；`<meta-data android:name="firebase_messaging_auto_init_enabled" android:value="false"/>` 恰好一条。
- 推送关闭时，启动时的重新注册、询问中继、新会话和修改通知偏好都不读取推送令牌（`getDevicePushTokenAsync` 一次也不调用）；用户打开推送时才显式读取一次并上报 `fcm` 令牌；关闭推送后不再读取（`src/push/__tests__/fcmOptIn.test.ts`）。安卓上 `getDevicePushTokenAsync` 调用的是 `FirebaseMessaging.getInstance().getToken()`（expo-notifications 58.1.11 的 `PushTokenModule.kt`）。按 Firebase 的接口文档，自动初始化只管启动时生成令牌和定期校验，显式调用 `getToken()` 照常生成令牌，所以开启推送时不需要重新打开自动初始化；expo-notifications 也没有提供打开它的接口。这一点要在真机上确认（29.5）。

下面各行需要第 1.1 行的安卓环境。29.1–29.2 不需要推送条件；29.4–29.5 需要带 `google-services.json` 的构建（Firebase 项目，v0.6.0 不准备，用户决定 3、P4-c）。不要把私钥、令牌或 Firebase 配置贴进本文件。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 29.1 | 服务端使用用户安装的 CA 签发的证书 | 1. 在 `$DEV` 里用 openssl 建一个测试 CA 和服务端证书（`subjectAltName` 写电脑的局域网 IP，模拟器写 `10.0.2.2`），私钥只放在 `$DEV`；<br>2. 第 1.3 行的服务端加 `--tls-cert "$DEV/hub.crt" --tls-key "$DEV/hub.key"`，`--public-url` 改成 `https://…`；<br>3. 先**不装** CA，在 App 里手动输入 `https://` 地址；<br>4. `adb push "$DEV/ca.crt" /sdcard/Download/`，在「设置 → 安全 → 加密与凭据 → 安装证书 → CA 证书」里安装（各品牌菜单名不同），再添加一次；<br>5. 在「受信任的凭据 → 用户」里删掉这个 CA，强制停止 App 后再打开 | 第 3 步：连接失败，显示证书错误，不提供「忽略证书错误」；第 4 步：添加成功，总览和实时推送正常；第 5 步：重新连接时又是证书错误。debug 构建和 release 构建各做一次（release：在 `mobile/android` 下不设 `OVP_ANDROID_UNSIGNED_RELEASE` 和 `OVP_ANDROID_KEYSTORE`，`./gradlew assembleRelease` 用模板自带的调试密钥签名，可以直接 `adb install`；不要生成签名密钥） | 未验证 |
| 29.2 | 明文 http 不变 | 用第 1.3 行的 `http://` 服务端添加，debug 构建和 release 构建各一次 | 与之前相同：先警告连接不加密、确认后能用；release 构建也不会因为网络安全配置而拒绝明文（`adb logcat -d \| grep -i cleartext` 没有 `Cleartext HTTP traffic … not permitted`） | 未验证 |
| 29.3 | 合并后的清单 | 第 21 节构建出的 `app-release-unsigned.apk`：`"$ANDROID_HOME"/build-tools/<版本>/aapt2 dump xmltree --file AndroidManifest.xml app/build/outputs/apk/release/app-release-unsigned.apk`，查找 `networkSecurityConfig` 和 `firebase_messaging_auto_init_enabled` | `networkSecurityConfig` 指向本 App 的资源（没有被某个 Maven 依赖替换）；`firebase_messaging_auto_init_enabled` 的值为 `false`，只有一条 | 未验证 |
| 29.4 | 开启推送之前没有 FCM 注册 | 带 `google-services.json` 的 debug 构建，全新安装（或清除数据）；打开 App、添加服务端、浏览各页，但**不**开启推送。然后：<br>1. `adb shell run-as com.tsix2019.omniviewplus ls shared_prefs files`；<br>2. 可选：让手机经电脑上的抓包代理上网（代理的 CA 按 29.1 装成用户 CA），看有没有访问 `firebaseinstallations.googleapis.com` 或 `fcmtoken.googleapis.com`（`android.clients.google.com`） | 没有 Firebase 的令牌和安装记录（例如 `shared_prefs/com.google.android.gms.appid.xml` 里没有令牌，`files` 里没有 `PersistedInstallation.*.json`）；抓包里没有上述地址的请求 | 未验证（无 Firebase） |
| 29.5 | 开启推送时显式注册 | 29.4 之后，在通知设置页打开推送（第 22.4 行的条件，需要推送中继）；再重复 29.4 的第 1 步，看第 22.5 行的接口；冷启动 App 一次 | 开启后出现令牌和安装记录，服务端上这台手机 `push_enabled: true`、`push_provider: fcm`；冷启动后仍能收到推送（自动初始化关着，令牌由 App 每次启动时重新读取上报） | 未验证（无 Firebase、无中继） |

## 30. 通知设置与小组件设置（p4-04 Task 11）

本机已经验证过的（Jest，推送注册、能力判定、节流、路由和 `Linking` 都是替身，不必重做）：
- 设置页「Notifications」分区的一行仍叫「Alerts on this phone」（中文「在这台手机上接收告警」）。推送关闭时副标题是「Through ntfy, Bark or Telegram, set up in the web panel」；推送开启时是「On · <最低级别> and above · <Full 或 Generic>」。点它打开 `/settings/notifications`（标题「Notifications」）。
- 通知设置页打开时先判断这个构建能否收原生推送。没有 Firebase 的安卓构建显示「Push is not available in this build」，默认（没有 `OVP_IOS_PUSH`）的 iOS 构建显示「Push is not available in this iPhone build」。这两种情况下没有推送开关，不询问服务端，也不读取通知权限。
- 能收推送的构建在页面打开时经 `requestPushAvailability`（第 28 节的节流，1 分钟内最多一次）问一次各服务端有没有中继，失败时不影响页面。
- 推送开关只在「构建能收推送」并且「至少一个已登录的服务端报告有中继」时显示（决定 3、P4-c）。推送已经开着时，即使中继没了也保留开关，以便关掉。没有中继时显示「None of your servers has a push relay」，说明中继由管理员在网页面板以「app」渠道配置。已退出的服务端即使记录里有中继也不算。
- 打开开关：权限被拒时显示「Notifications for OmniViewPlus are turned off in the system settings.」，并有「Open system settings」按钮；打开页面时系统已经不再询问（`canAskAgain` 为 false）也显示这条，回到 App 时重新读取。中继在这期间消失（`unavailable`）时显示上面的「没有中继」提示；取不到令牌或注册出错（`failed`）时显示「Could not get a push token from the system. Try again later.」；被之后的关闭操作取消（`cancelled`）时什么都不显示。
- 推送开着时才显示「Minimum severity」（Info、Warning、Critical）、「Notification content」（Full、Generic，各带一段说明）和严重告警的开关：iOS 叫「Live Activity for critical alerts」，安卓叫「Ongoing notification for critical alerts」。这个开关只改偏好，由小组件监视器（`watchWidgets`）重画或结束常驻显示。
- 「Servers」一节逐个列出服务端：「Registered for push」「Push relay available」「No push relay. …」（不论是否已注册，没有中继就这样写）「Last check failed: <原因>」「Signed out」「Not checked yet」。
- 页面始终有「Get alerts through the server channels」一段，引导使用网页面板的 ntfy、Bark、Telegram 渠道；「Notifications in the app guide」按 App 语言打开官网的手机 App 页（中文为 `/zh/guide/mobile-app`）。
- 页面最下面是「Home screen widgets」，打开 `/settings/widgets`（标题「Widgets」）。小组件页写明小组件跟随 App 中当前选中的服务端，列出该服务端总览里的设备，最多选 4 台（第 5 台被拒并提示「You can choose up to 4 devices.」）。每个服务端的选择分开保存。服务端上已删除、但仍被选中的设备显示为「Device <id> (no longer on the server)」，可以点掉。已退出的服务端不提供选择。「Refresh widgets now」越过自动刷新的 30 秒节流立即刷新，成功时显示「Widgets updated at HH:mm.」，失败时显示「Could not reach the server; the widgets keep their last data.」。
- 页面上不显示任何推送令牌或小组件令牌。

下面各行需要第 1.2 行的开发构建。30.4–30.6 还需要推送条件（Firebase 项目和推送中继，v0.6.0 都不准备，用户决定 3、P4-c）。不要把推送令牌贴进本文件。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 30.1 | 设置入口 | 点 Settings 标签，看 Notifications 分区；再把 App 语言切成中文 | 一行「Alerts on this phone」，副标题「Through ntfy, Bark or Telegram, set up in the web panel」，右边有箭头；中文为「在这台手机上接收告警」「通过在网页面板配置的 ntfy、Bark 或 Telegram」 | 未验证 |
| 30.2 | 没有推送能力的构建 | 第 1.2 行的开发构建（没有 `google-services.json`），打开 30.1 那一行 | 页面顶部是「Push is not available in this build」；没有推送开关，没有系统通知权限弹窗；下面有「Get alerts through the server channels」、「Notifications in the app guide」和「Home screen widgets」；服务端的审计日志里没有新的 `mobile.push` | 未验证 |
| 30.3 | 官网链接 | 点「Notifications in the app guide」，App 语言为中文时再点一次 | 系统浏览器打开官网的手机 App 页，中文时打开中文页 | 未验证 |
| 30.4 | 没有中继 | 带 FCM 的构建，服务端没有启用的 App 渠道，打开通知设置页 | 没有推送开关，显示「None of your servers has a push relay」；Servers 里该服务端写「No push relay. …」；不弹权限框 | 未验证（无 Firebase） |
| 30.5 | 有中继时开启 | 第 22.4 行的条件，打开通知设置页，打开「Push notifications」，允许权限；再改 Minimum severity 和 Notification content | 出现开关；开启后显示两组选项和严重告警开关，Servers 里写「Registered for push」；第 22.5 行的接口里偏好随之改变；设置页那一行的副标题变成「On · … and above · …」 | 未验证（无 Firebase、无中继） |
| 30.6 | 拒绝权限 | 30.5 的条件，开启时拒绝权限（安卓 13+ 连续拒绝两次）；再点「Open system settings」，允许通知后回到 App | 开关保持关闭，显示「Notifications for OmniViewPlus are turned off in the system settings.」；按钮打开本 App 的系统设置；回到 App 后提示消失，可以再次开启 | 未验证（无 Firebase、无中继） |
| 30.7 | 小组件设备选择 | 通知设置页最下面点「Home screen widgets」；依次点 5 台设备，再点掉一台；回到桌面看设备小组件 | 页面写明当前服务端名；前 4 台显示「Selected」和 ✓，第 5 台被拒并提示「You can choose up to 4 devices.」；点掉一台后提示消失；设备小组件在约一次刷新内显示所选设备（小尺寸显示第一台），不需要回到 App 再操作 | 未验证 |
| 30.8 | 已删除的设备 | 30.7 之后在网页面板删除一台已选的设备，回到小组件页 | 那台设备显示为「Device <id> (no longer on the server)」，点它后从选择中去掉，可以再选别的设备 | 未验证 |
| 30.9 | 立即刷新 | 小组件页点「Refresh widgets now」；再开飞行模式点一次 | 第一次显示「Widgets updated at HH:mm.」（本地时间），小组件的更新时间随之变化；飞行模式下显示「Could not reach the server; the widgets keep their last data.」，小组件保留原来的数据 | 未验证 |
| 30.10 | 切换服务端 | 加好第 18 节的服务端 B，在服务端列表切到 B，再打开小组件页 | 页面写 B 的名称，列出 B 的设备，A 的选择不显示也不丢失；切回 A 后 A 的选择还在 | 未验证 |
| 30.11 | 读屏 | 打开 TalkBack（iOS VoiceOver），在通知设置页和小组件页左右滑动 | 推送开关和严重告警开关读作开关并读出名称；Minimum severity、Notification content 的选项读作单选按钮；已选设备读出「Selected」 | 未验证 |

## 31. Maestro 冒烟（p4-04 Task 13）

本机已经验证过的（不必重做）：
- `mobile/scripts/e2e-hub.sh` 的服务端部分（Windows 的 Git Bash，Go 1.26，真的 `ovp-hub -tags nowebui` 和 `ovp-agent`，数据在仓库外的临时目录）：
  - 构建两个程序，在 `127.0.0.1:4399` 启动服务端，用 `setup_code`（读自 `<data-dir>/setup-code`）加 `Origin` 头创建管理员，创建设备 `maestro-device`，启动采集端，约 10 秒后总览里该设备为 `online`；
  - 管理员密码每次随机生成，只写在工作目录的 `maestro.env`；设备令牌只写在工作目录的 `agent/token`；这些和 setup code 都不会打印，失败时给出的服务端日志会去掉含 `setup` 的行；
  - 用这个管理员调用 `POST /api/v1/mobile/login`（手机密码登录用的接口）返回 200；
  - 服务端和采集端的更新检查是关的（日志里没有任何 GitHub 请求）；
  - `--stop` 和 `--run <目录> -- <命令>` 结束后（包括命令失败时）两个进程都不在、4399 端口已关闭、工作目录已删除；目录不在仓库内、非空或没有脚本自己的标记文件时脚本拒绝使用或删除；另一个服务端占着端口时拒绝启动，并且不会动那个服务端。
- Jest（`scripts/__tests__/maestroFlow.test.ts`）：`maestro/smoke.yaml` 里点击或断言的每一段文字都是 `src/i18n/en.json` 里的英文字符串，每个 `id` 都是 App 源码里真实存在的 `testID`；流程里没有自带的密码或令牌。文件本身用 `js-yaml` 解析通过（两个 YAML 文档：配置头和 24 条命令）。
- 两个脚本通过 Docker 里的 shellcheck 0.10.0（`-s bash`）。

下面各行需要一台运行中的安卓模拟器（API 35）和第 1.2 行那样的 APK（`direct` 渠道，英文界面；模拟器的语言要设成 English (US)）。Maestro 没有在本机运行过，流程里的选择器都是按真实界面的代码推出来的，第 31.4 行会暴露其中的偏差。

**安装 Maestro（不要用 `curl … | bash`）。** 从 Maestro 项目的 GitHub Releases 页面下载 `2.13.0` 版的发布 zip，把页面上或你自己算出的 SHA-256 与下载的文件核对（`sha256sum maestro.zip`），一致后再解压到一个新的空目录，把其中的 `bin/maestro` 路径放进环境变量 `MAESTRO`。需要 Java 17。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 31.1 | 准备测试服务端 | 在仓库根目录用 Git Bash 运行 `bash mobile/scripts/e2e-hub.sh "$HOME/ovp-e2e"`（目录要在仓库之外、不存在或为空） | 最后两行是 `e2e hub ready: maestro-device is online …` 和 `flow variables: …/maestro.env`；`curl http://127.0.0.1:4399/healthz` 返回 `{"status":"ok"}` | 未验证（服务端部分见上，已在本机验证过；这一行是用户自己再跑一次） |
| 31.2 | 模拟器能连到服务端 | 启动模拟器，在模拟器的浏览器里打开 `http://10.0.2.2:4399/healthz` | 显示 `{"status":"ok"}`（`10.0.2.2` 是模拟器看到的宿主机回环地址；服务端只监听 `127.0.0.1`，局域网内的别的机器连不上） | 未验证 |
| 31.3 | 跑整条流程 | `MAESTRO=<maestro 路径> bash mobile/scripts/e2e-android.sh <apk 路径> "$HOME/ovp-e2e"` | 先装好 APK，Maestro 逐条命令都是 `COMPLETED`，最后是流程通过，退出码 0；整个过程中没有出现锁屏（`lock-gate`），因为 App 锁默认关闭 | 未验证 |
| 31.4 | 流程里各步骤的选择器 | 31.3 不通过时，看 Maestro 停在哪条命令。特别留意：①点「Server address」「Username」「Password」这几个标签能否让对应输入框获得焦点（输入框的无障碍名称是这些标签，上面另有一份只作显示的同名文字；如果点到的是文字而不是输入框，需要给输入框加 `testID` 并改用 `id`）；②设备卡片是一个整体按钮，名称包含在它的无障碍标签里，所以用正则 `.*maestro-device.*` 断言；③点「About」用 `index: 1` 选第二个匹配（第一个是分区标题）；④设置标签、返回键 `back` | 每一条要么通过，要么给出需要改的选择器；偏差记在「结果」里，不要靠放宽断言来通过 | 部分（CI，2026-12-14，运行 49240680862）：①的三个标签点了之后都输入成功，到点「Sign in」为止各条都 `COMPLETED`；在等 `device-card-1` 时失败，原因是卡片在模拟器屏幕下方而流程没有滚动，已改为 `scrollUntilVisible`（6c80d5d），②③④未验证 |
| 31.5 | 流程走过的界面 | 31.3 通过时用 `maestro studio` 或人工核对：手动输入 → 服务端地址（`http://10.0.2.2:4399`，出现明文确认）→ 密码方式 → 登录 → 总览出现 `maestro-device` → 设备详情有「Open in the web panel」→ 设置 → 关于页有「App version」和「Check for updates」 | 与流程一致。管理员密码登录走的是 `/api/v1/mobile/login`，服务端的手机设备列表里多出一台名为本 App 的设备 | 未验证 |
| 31.6 | 清理 | 31.3 之后运行 `bash mobile/scripts/e2e-hub.sh --stop "$HOME/ovp-e2e"` | 打印 `e2e hub stopped`；4399 端口不再应答，`$HOME/ovp-e2e` 已删除（里面有随机的管理员密码和设备令牌） | 未验证 |

CI 里的 Maestro 作业已在 `mobile.yml` 的 `e2e` 作业中（p4-04 Task 14，Maestro 的 zip 按 `mobile/maestro-cli.sha256` 固定，首次运行见 `docs/verification/p4-release.md` 第 1.7 行）。作业里的命令是：

```
bash mobile/scripts/e2e-hub.sh --run "$RUNNER_TEMP/ovp-e2e" -- \
  bash mobile/scripts/e2e-android.sh <apk> "$RUNNER_TEMP/ovp-e2e"
```

（`MAESTRO` 指向已校验的 `bin/maestro`；`<apk>` 需要是能安装的构建，也就是用一次性调试密钥签名的 release 或 debug APK。）

CI 上的第一次运行结果见 `docs/verification/p4-release.md` 第 1.7 行。流程失败时，`e2e-android.sh` 会把屏幕上各视图的文字、id 和无障碍描述（不含密码框）以及 App 的 JavaScript 日志打到作业日志里，因为 Maestro 自己的调试输出含密码，不作为构件保存。


## 32. 网页面板的手机设备卡片与 `app` 渠道表单（p4-01 Task 16 Step 9）

不需要手机：用浏览器打开开发服务端（带网页面板的构建，或 `pnpm --dir web run dev` 指向 `-tags nowebui` 的服务端，数据在仓库外的临时目录），准备一个管理员和一个操作员账户。配对用 curl 模拟 App：`POST /api/v1/mobile/pair/complete`，正文 `{"code":"<8 位数字>","name":"curl-phone","platform":"android"}`（手动输入方式，不带 `key`）。第 32.7 行要用到第 32.2 行得到的手机令牌：只放在终端变量里，不要贴进本文件。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 32.1 | 添加手机对话框 | 管理员登录，账户 → 手机设备（Account → Phones）→ 添加手机（Add phone） | 弹出配对二维码、服务端地址和 8 位配对码，倒计时从 5 分钟开始；到期后显示「This code has expired.」（中文「配对码已过期。」）和「New code」按钮，点它得到新的码 | 已在本机浏览器实测（2026-12-14，内置浏览器 + 本机开发服务端） |
| 32.2 | 配对后自动关闭 | 对话框开着时用上面的 curl 提交当前配对码 | curl 返回 200 和 `token`、`widget_token`；对话框显示「curl-phone is paired.」后自动关闭；列表出现 curl-phone，平台 Android，App 版本为空，最近在线有值，推送为「Off」（中文「未开启」） | 已在本机浏览器实测（2026-12-14）：对话框在 curl 配对后自动关闭，列表出现新手机；中文和 emoji 名称显示正常 |
| 32.3 | 配对码只能用一次 | 用同一个码再提交一次 | `401 invalid_pair_code`；列表没有多出一台 | 未验证 |
| 32.4 | `app` 渠道表单（管理员） | 设置 → 渠道 → 新建，类型选「Phone app」（中文「手机 App」，即 `app`）；先不填中继地址（`relay`）保存，再填 `https://relay.example.com` 保存 | 有「所有用户的手机 / 以下用户的手机」选择和中继地址输入框，输入框下有只有管理员能设置的提示；不填时保存失败，提示包含 `push relay is not configured`；填了之后能保存 | 部分实测（2026-12-14）：不填中继地址保存被服务端拒绝并显示「push relay is not configured」；「以下用户的手机」列出用户且未选时提示至少选一个。填中继地址后保存的部分未验证 |
| 32.5 | `app` 渠道表单（操作员） | 换操作员登录，打开 32.4 保存的渠道 | 中继地址只读，显示管理员填的值；改别的字段（例如名称）能保存，中继地址不变。另用操作员的 API 令牌 `PUT` 同一渠道并改 `relay`，返回 `403 forbidden` | 未验证 |
| 32.6 | 没有手机开推送时的测试 | 管理员在 32.4 的渠道上点「发送测试」（curl-phone 没有注册推送） | 测试失败，提示包含 `no paired phone has push notifications turned on`，不显示成功（终审修正，见规格 4.5 第 4 条）；不会向 `relay.example.com` 发出请求 | 未验证 |
| 32.7 | 吊销 | 回到账户 → 手机设备，吊销 curl-phone 并确认 | 显示「Phone revoked.」（中文「已吊销。」），列表里没有它；用 32.2 的手机令牌请求 `GET /api/v1/me` 返回 `401` | 已在本机浏览器实测（2026-12-14）：吊销后列表移除，该手机令牌请求 `/api/v1/mobile/summary` 立即返回 401，另一台不受影响 |
| 32.8 | 中文界面 | 把账户语言切到中文，重看 32.1、32.4 | 卡片标题「手机设备」、按钮「添加手机」、表格列名和渠道表单都是中文，没有漏翻的英文 | 已在本机浏览器实测（2026-12-14）：卡片、对话框、渠道表单均为中文 |

## 33. 第 4 期终审后修正的设备项

下面各行对应终审后的修正（FA、FB 报告）。代码层面的行为已经由 Jest 核对，设备上的表现都没有验证过。不要把令牌贴进本文件或截图。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 33.1 | 重定向被拒绝时的报错 | 在开发服务端前放一个反向代理，把所有请求以 301 或 302 重定向到服务端的另一个地址（例如 Caddy 的 `redir`），App 的「Enter the address manually」填代理地址并配对；已配对后再让代理开始重定向，回到 App 刷新总览；iOS 和安卓各做一次 | 配对时显示「The server redirected the app to another address…」（中文「服务端把请求重定向到了另一个地址…」），不显示「不是 OmniViewPlus 服务端」；已配对时的请求同样提示，不退出登录，令牌不会出现在重定向目标的访问日志里；这个报错在 Hermes 的 `fetch`（RN 的 `fetch`、expo/fetch）里如何表现，以真机为准，记下原始错误文字 | 未验证 |
| 33.2 | 关闭推送时注销 FCM 或 APNs | 需要第 22.4 行的条件（带 `google-services.json` 的安卓构建；iOS 需要付费账号）：打开推送并确认令牌已注册，再在通知设置页关闭推送；看 22.5 的接口和 `adb logcat -d \| grep -i -e FirebaseMessaging -e deleteToken` | 服务端上 `push_enabled: false`；安卓上 FCM 令牌被删除（再打开推送时拿到新令牌），iOS 上调用了 `unregisterForRemoteNotifications`；没有 Firebase 的构建上关闭推送不报错、不卡住 | 未验证（无 Firebase、无中继） |
| 33.3 | 后台任务的注册与注销 | 新装 App，添加服务端，推送关闭，「Update widgets in the background」保持关闭，打开 App 一次：`adb shell dumpsys jobscheduler \| grep -c com.tsix2019.omniviewplus`（iOS 看 `BGTaskScheduler` 的待处理请求）。再打开开关，等几秒再数一次；关掉开关再数一次；最后只打开推送和「Ongoing notification for critical alerts」（第 22.4 行的条件）再数 | 开关关闭且没有常驻显示时没有本 App 的后台任务（从旧版本升级时旧注册也被移除）；打开开关后出现；关掉开关后消失；开关关闭但常驻显示能显示时任务存在，常驻显示不能显示时消失；日志里没有未定义任务的警告 | 未验证 |
| 33.4 | 上传 App Store 时不含麦克风字符串 | 需要 Mac 和付费账号：构建 iOS 发布版 `.ipa`（第 21 节），`unzip -p <ipa> 'Payload/*/Info.plist' \| plutil -p -` 看用途字符串，再上传到 App Store Connect（TestFlight） | `Info.plist` 里只有 `NSCameraUsageDescription` 和 `NSFaceIDUsageDescription`，没有 `NSMicrophoneUsageDescription`；上传没有 ITMS-90683（缺少用途字符串）警告，也没有因为 expo-camera 链接音频接口而要求补麦克风说明 | 未验证（无 Mac、无付费账号） |
| 33.5 | 配对链接要替换另一个用户时先询问 | 1. 在服务端建用户 `alice` 和 `bob`；2. 用 alice 配对这台手机（QR 或 `ovp://pair` 链接）；3. 在网页面板以 bob 登录，生成新的配对码，用 `adb shell am start -a android.intent.action.VIEW -d 'ovp://pair?…'`（或扫码）打开链接；4. 弹出「Replace the account on this server?」时先选「Stay signed in as alice」，看账户 → 手机设备；5. 再重做 3，选「Sign in as bob」 | 第 4 步：显示「Pairing cancelled…」，仍以 alice 登录，bob 的手机设备列表里没有新会话（服务端已吊销）；第 5 步：以 bob 登录，alice 的会话被替换。同一用户重新配对不询问；手动输入配对码和密码登录不询问 | 未验证 |
| 33.6 | 拒绝替换时服务端连不上 | 重做 33.5 的第 1–3 步；弹出确认框后停掉开发服务端，选「Stay signed in as alice」；再启动服务端，在网页面板看 bob 的账户 → 手机设备 | App 显示「Pairing cancelled…」，仍以 alice 登录；吊销没能送达，所以被拒绝的会话**仍列在 bob 的手机设备里**，要在网页面板手动吊销（官网指南已写明这一情况）；吊销后用那个令牌的请求得到 401 | 未验证 |
