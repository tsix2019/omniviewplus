# 第 4 期：手机 App 的真机与模拟器检查

手机 App（`mobile/`）只在 Jest（React Native Testing Library，相机、路由与原生模块都是替身）、TypeScript 类型检查、ESLint 和 `expo prebuild` 中验证过，没有在任何安卓模拟器、真机或 iOS 模拟器上运行过（用户决定 2：暂不做原生构建；本机没有 Android SDK、模拟器和 Mac）。本清单列出只有在真实运行时里才能确认的项，来自 p4-02 计划各任务中需要模拟器或真机的步骤，后续任务继续往里追加。

本机已经验证过的（不必重做）：
- 根布局在偏好与服务端列表读完之前不画任何东西，读完后才按保存的主题和语言渲染。
- 启动页按服务端状态跳到 `/overview` 或 `/connect`。
- 添加服务端首页、手动输入、配对确认和扫码四个页面的行为，包括：
  - 明文 http 的确认；
  - 配对码与必填项的检查；
  - 两步验证；
  - 429 时显示剩余分钟并在 `Retry-After` 内禁用提交；
  - 重新配对时旧会话吊销失败（`revoke.outcome` 为 `failed`，包括 `error` 为 `null` 的情况）的提示。
- 扫码后只进入确认页，经 `connectWithScan` 发送密钥 `k`，界面上不出现密钥，扫码过程不写日志。
- 相机权限的首次请求、拒绝后再请求、永久拒绝后打开系统设置，以及从设置回来后重新读取权限。

以上都只在替身上验证过。

编写时的代码：p4-02 Task 14–15（`phase-4`，78475a8 起）
编写日期：2026-12-13

> **本清单中没有任何一项做过。** 由用户逐项填写：「结果」列写「通过」「不通过」或「未验证」，不通过时写看到的现象；不做的行写「未验证」和原因，不要留空。不要把手机令牌、配对二维码的内容或其中的 `k=` 密钥贴进本文件，截图里也要遮住二维码。

## 1. 准备

| # | 步骤 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 1.1 | 安卓环境 | 装 Android Studio（Android SDK 与一个 API 34 或 35 的模拟器，需要 Windows 的虚拟化平台/WHPX），或准备一台打开了 USB 调试的安卓手机 | `adb devices` 列出模拟器或手机 | 未验证 |
| 1.2 | 开发构建 | 在 `mobile/` 下 `pnpm install --frozen-lockfile`，然后 `EXPO_NO_TELEMETRY=1 pnpm android`（即 `expo run:android`，首次会先 prebuild 再用 Gradle 构建）。生成的 `android/` 不要提交；本步骤只用 RN 模板自带的调试密钥库，不要生成任何发布签名密钥 | App 装好后自动打开并连上 Metro | 未验证 |
| 1.3 | 开发服务端 | 在仓库外建临时目录：`DEV=$(mktemp -d)`，然后 `go run -tags nowebui ./hub/cmd/ovp-hub serve --listen 0.0.0.0:4399 --data-dir "$DEV/data"`。初始化码在 `$DEV/data/setup-code`；用网页或 curl（带 `setup_code` 与同源 `Origin`）建管理员。做完后 `rm -rf "$DEV"` | 模拟器里用 `http://10.0.2.2:4399` 能访问；真机用电脑的局域网地址 | 未验证 |
| 1.4 | iOS（需要 Mac） | 有 Mac 时 `EXPO_NO_TELEMETRY=1 pnpm ios`，在 iOS 模拟器上重复第 2、3 节。不需要 Apple 开发者账号 | 与安卓相同 | 未验证（无 Mac） |

## 2. 启动与添加服务端首页（p4-02 Task 14 Step 10）

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 2.1 | 首页 | 全新安装后打开 App | 大标题「OmniViewPlus」、说明文字、「Scan the pairing QR code」与「Enter the address manually」两个按钮和单点登录提示；系统语言为中文时显示中文 | 未验证 |
| 2.2 | 启动不闪 | 在任务 16 的设置页（或临时改 `usePrefs`）选深色、系统为浅色，彻底关闭 App 再打开；再反过来试一次 | 从第一帧起就是所选主题，没有先闪一下另一种主题；状态栏文字颜色与主题相反 | 未验证 |
| 2.3 | 启动不卡 | 冷启动十次 | 每次都在 1 秒内出现首页（根布局在存储读完前不画任何东西，这里看不会一直白屏），日志里没有「Attempted to navigate before mounting the Root Layout」 | 未验证 |
| 2.4 | 未建页面 | 在任务 16 之前，配对成功后的 `/overview` | 显示 Expo Router 的「Unmatched Route」页面，这是预期的；任务 16 之后改为标签页 | 未验证 |

## 3. 扫码、手动输入与配对确认（p4-02 Task 15 Step 12）

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 3.1 | 明文 http 的确认 | 点「Enter the address manually」，输入 `http://10.0.2.2:4399` | 出现黄色「Unencrypted connection」横幅与勾选行，「Pair」按钮变灰；勾选后可点；改动地址后勾选被清除 | 未验证 |
| 3.2 | 配对码检查 | 配对码填 `1234`，点「Pair」 | 显示「The pairing code has 8 digits.」，没有发出请求 | 未验证 |
| 3.3 | 相机权限的首次请求 | 返回首页，点「Scan the pairing QR code」 | 系统立即弹出相机权限请求 | 未验证 |
| 3.4 | 拒绝一次 | 在 3.3 的弹窗里拒绝 | 显示「Camera access is needed」、「Allow camera access」和「Enter the address manually」；点「Allow camera access」再次弹出系统请求 | 未验证 |
| 3.5 | 永久拒绝 | 安卓上连续拒绝两次（或选「不再询问」） | 按钮变为「Open system settings」，点后打开本 App 的系统设置页；「Enter the address manually」仍可用 | 未验证 |
| 3.6 | 从设置回来 | 在 3.5 打开的设置页里允许相机，返回 App | 不用离开扫码页，直接显示相机画面 | 未验证 |
| 3.7 | 相机画面 | 允许相机后 | 显示相机画面和底部的玻璃提示条（安卓 12+ 为半透明表面加描边）及「Enter the address manually」 | 未验证 |
| 3.8 | 非配对二维码 | 扫一个普通网址的二维码 | 提示条变为「This is not an OmniViewPlus pairing code.」，不跳转 | 未验证 |
| 3.9 | 配对二维码 | 在网页面板「账户 → 手机设备 → 添加手机」显示二维码，用 App 扫描 | 只跳到「Pair this phone」确认页一次，显示服务端地址和 8 位配对码，**不显示**密钥，也没有自动提交；点「Pair」后配对成功（跳转见 2.4） | 未验证 |
| 3.10 | 扫码配对不受错码次数影响 | 先在手动输入页对同一个配对码输错 5 次，使手动输入作废；再扫描同一个二维码并点「Pair」 | 扫码配对仍然成功（决定 P4-e：带密钥的扫码不计入错码次数） | 未验证 |
| 3.11 | 扫码不写日志 | 3.9 期间运行 `adb logcat -d \| grep -i "ovp://pair"`，再搜二维码 `k=` 后面的前 6 个字符 | 两次都没有结果 | 未验证 |
| 3.12 | 深链 | `adb shell am start -a android.intent.action.VIEW -d "ovp://pair?u=http%3A%2F%2F10.0.2.2%3A4399&c=<8 位码>&k=<二维码里的 k>"`（在网页面板新生成一个配对二维码，用电脑上的二维码识别工具读出这三个值；不要保存或转贴，用完即作废） | App 打开「Pair this phone」确认页，先要求确认明文 http，不会自动提交；缺 `k` 或 `c` 的链接显示「Invalid pairing link」 | 未验证 |
| 3.13 | 锁定时间 | 手动输入页选「Use a password」，连续输错密码 5 次 | 第 5 次之后显示「Too many failed sign-in attempts. Try again in 15 minutes.」之类的剩余分钟数，「Sign in」按钮变灰，到时间后恢复 | 未验证 |
| 3.14 | 两步验证 | 用开启了 TOTP 的账户以密码登录 | 先出现「Two-step verification code」输入框和提示，填对后登录成功 | 未验证 |
| 3.15 | 重新配对时吊销失败 | 同一地址已配对的情况下，在服务端前面临时放一个反向代理，让 `DELETE /api/v1/mobile/self` 返回 502，经代理地址重新配对 | 配对成功后先显示「The previous pairing is still active」及去网页面板吊销旧记录的说明，点「Continue」才离开；网页面板的手机设备列表里确实多出旧的一条，手动吊销后消失 | 未验证 |
| 3.16 | 中文 | 系统语言改为简体中文，重复 3.1、3.4、3.9 | 全部文字为中文，没有英文残留 | 未验证 |
| 3.17 | 无障碍 | 打开 TalkBack，走一遍 3.1、3.4、3.9 | 勾选行读作「复选框」并读出选中状态；按钮、输入框都有名称；错误横幅出现时会被朗读 | 未验证 |
