# スクリプトでインストール {#install-with-the-script}

::: info 機械翻訳
このページは英語版をもとに機械翻訳した下書きで、まだネイティブスピーカーの校正を受けていません。誤りを見つけたら GitHub で修正を提案してください（[翻訳ガイド](https://github.com/tsix2019/omniviewplus/blob/main/CONTRIBUTING.md#translations)）。
:::

ハブは、自身のアドレスを埋め込んだエージェント用のインストールスクリプトを 2 つ配信します。

- `https://<hub>/install.sh`：Linux、macOS、FreeBSD 用（POSIX `sh`）
- `https://<hub>/install.ps1`：Windows 用（PowerShell）

完全なコマンドをいちばん簡単に得るには、パネルの **Settings → Devices → Add device** を使います。

## Linux と macOS のエージェント {#agent-on-linux-and-macos}

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token>
```

root として実行します。スクリプトは次のことを行います。

1. オペレーティングシステム、CPU アーキテクチャ、サービスマネージャーを検出します。
2. 対応するエージェントをハブ（`/dl/`）からダウンロードします。失敗した場合は GitHub Releases にフォールバックします。
3. ダウンロードしたファイルの SHA-256 チェックサムを検証します。
4. ダウンロードしたエージェントを一度実行し、このマシンで動作することを確認します。
5. `ovp-agent install` を実行します。これはエージェントを最終的な場所にコピーし、設定ファイルを書き込み、サービスを登録します。

OpenWrt では、スクリプトは既定で、署名付きの OmniViewPlus パッケージフィードからパッケージ `omniviewplus-agent` と、LuCI がある場合は `luci-app-omniviewplus` をインストールし、それができないときは上記の手順にフォールバックします。`--no-feed` を付けると、最初から上記の手順を使います。[OpenWrt, ImmortalWrt and iStoreOS](/guide/install-openwrt) をご覧ください。

### チェックサムが防ぐもの {#what-the-checksum-protects-against}

- ハブからダウンロードする場合、スクリプトはハブの `/dl/SHA256SUMS` とファイルを照合します。この一覧はハブ自身が生成し、署名はしていません。そのため、破損したダウンロードは防げますが、ハブは信頼することになります。ハブには `https` のアドレス（`OVP_PUBLIC_URL`）を設定してください。そうしないと、ネットワーク経路上の誰でも両方のファイルを差し替えられます。
- GitHub からダウンロードする場合、スクリプトはリリースの `SHA256SUMS` と照合します。スクリプトは署名ファイル `SHA256SUMS.sig` を確認しないので、`--github-mirror` で指定するダウンロードミラーは信頼できるものにしてください。`ovp-agent update` は署名を確認し、パネルから配信されたアップグレードについては v0.4 以降のエージェントも確認します（[署名付きのアップグレード配信](/guide/update-checks#signed-push)を参照）。
- `https` には、証明書を検証する `curl`、GNU `wget`、`uclient-fetch` を使います。BusyBox の `wget` は、検証されない接続のリスクを受け入れる `--insecure-download` を指定しない限り使いません。

### 検証済みのプラットフォーム {#tested-platforms}

systemd と Docker の経路は CI と自動テストで動作を確認しています。Windows サービス、launchd、procd、OpenRC、FreeBSD rc.d のインストール経路は、このリリースではまだ実際のシステムでテストしていません。OpenWrt では、パッケージフィードからのインストール（自動テストが OpenWrt x86_64 のコンテナで実行します）と単体のバイナリのどちらも、実際のルーターではテストしていません（[検証状況](/guide/install-openwrt#verification-status) を参照）。報告を歓迎します。Issue を作成してください。

### スクリプトのオプション {#script-options}

| オプション | 意味 |
|---|---|
| `--hub <url>` | ハブのアドレス。既定はスクリプトを配信したハブです |
| `--token <token>` | **Add device** で作成したデバイストークン。環境変数 `OVP_TOKEN` からも読み込みます |
| `--enroll-token <token>` | 登録トークン。1 つのコマンドで多数のマシンを登録するためのものです。`OVP_ENROLL_TOKEN` からも読み込みます |
| `--name <name>` | デバイスが初めて登録されるときに使う表示名 |
| `--github-mirror <prefix>` | GitHub へのフォールバック時に使うダウンロードミラーのプレフィックス |
| `--no-service` | バイナリをインストールしますが、サービスは登録しません（OpenWrt ではパッケージもインストールしません） |
| `--no-feed` | OpenWrt：OmniViewPlus フィードのパッケージの代わりに、単体のバイナリと専用のサービス `/etc/init.d/ovp-agent` をインストールします |
| `--feed-url <url>` | OpenWrt：`https://tsix2019.github.io/omniviewplus/openwrt` の代わりに、このパッケージフィードのコピーを使います。`https` のみです。キーはスクリプトに固定されたものと一致する必要があり、スクリプトは単体のバイナリにフォールバックせずに停止します |
| `--enable-docker` | コンテナのメトリクスとログのために、エージェントにコンテナランタイムのソケットの使用を許可します。systemd のみ。エージェントは root と同等になります。[コンテナと SMART データへのアクセス](/reference/agent-config#privileges) を参照してください |
| `--enable-smart` | エージェントに `smartctl` による SMART データの読み取りを許可します。systemd のみ。エージェントは root と同等になります。[コンテナと SMART データへのアクセス](/reference/agent-config#privileges) を参照してください |
| `--disable-docker`、`--disable-smart` | 許可を取り消します。選択は設定ファイルに保存されるので、これらのオプションを付けずに実行すると以前の許可が維持されます |
| `--enable-journal` | Logs タブのために、エージェントのサービスユーザーにシステムジャーナルの読み取りを許可します（`systemd-journal` グループに追加します）。ハブがログを要求できるのは、エージェントに `OVP_SYSTEM_LOGS=true` もある場合だけです。systemd のみ。すべてのシステムログへのアクセスを与えますが、エージェントを root と同等にはしません。[システムログ](/reference/agent-config#system-logs) を参照してください。`--enable-journal=false` と `--disable-journal` で取り消します |
| `--probe-write` | 複数ステップのプローブに、`POST`、`PUT`、`DELETE` リクエスト、リクエストボディ、抽出した値の送信を許可します。これがないと `GET` と `HEAD` だけを送ります。すべてのサービスマネージャーに適用されます。`--probe-write=false` で再び無効にします。このオプションを付けずに実行すると保存された選択が維持されます。[プローブでの書き込みリクエスト](/reference/agent-config#probe-write) を参照してください |
| `--insecure-download` | 証明書を検証しない BusyBox の `wget` による `https` ダウンロードを許可します。おすすめしません |
| `--dry-run` | 何も変更せず、実行する内容を表示します |
| `--uninstall` | インストール済みのバイナリを実行せずに、サービスとエージェントを削除します。設定ファイル、状態ディレクトリ、サービスユーザーは残ります。OpenWrt ではパッケージ、フィードとそのキーを削除し、`/etc/config/omniviewplus`、`/etc/omniviewplus`、`/etc/ovp-agent` は残します |
| `--purge` | OpenWrt のみ、`--uninstall` と組み合わせて使います：`/etc/config/omniviewplus`、`/etc/omniviewplus`、`/etc/ovp-agent` もデバイストークンごと削除します。それ以外ではスクリプトはこれを拒否します。設定ファイルと状態ディレクトリは手動で削除してください |

### コンテナと SMART データ {#containers-and-smart-data}

systemd では、エージェントは特権を持たないユーザーとして動作し、Docker ソケットやディスクにアクセスできないため、許可するまでコンテナと SMART は非対応として報告されます。どちらの権限もエージェントのサービスユーザーを root と同等にするので、明示的に有効にする必要があります。

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token> --enable-docker --enable-smart
```

取り消すには、`--disable-docker` と `--disable-smart` の一方または両方を付けてスクリプトをもう一度実行します。これらのオプションなしで実行すると、スクリプトは設定ファイルの内容を維持します。これらのオプションが変更するのは systemd のユニットだけです。OpenRC ではエージェントはどちらの権限も得られず、procd と launchd ではもともと root として動作します。NVMe ディスクを含む詳細は [コンテナと SMART データへのアクセス](/reference/agent-config#privileges) にあります。

### 開発ビルドのエージェントをアップグレードする {#upgrade-from-v01}

v0.4.0 が最初の公開リリースです。新規インストールではこのセクションの作業は不要です。これは、コンテナと SMART のコレクターが追加される前にソースからビルドされた、以前の開発ビルドでインストールしたエージェント向けです。パネルから配信されたアップグレードや `ovp-agent update` が置き換えるのはエージェントのバイナリだけです。サービスの定義は、以前のインストールが書いたまま残ります。それでも新しいコレクターは動作し、温度、ほとんどの GPU、プール、サービスなど、追加の権限が不要なものは報告を始めます。コンテナのメトリクスとログ、SMART データが必要な場合は、そのマシンで `--enable-docker` または `--enable-smart` を付けてインストールスクリプトを再実行してください。systemd のユニットに権限を加える方法はこれしかありません。スクリプトは新規インストールと同じようにトークン（`--token`、`--enroll-token`、または `OVP_TOKEN`）を求めますが、**Add device** のコマンドは使わないでください。マシンに 2 つ目のデバイスが作られてしまいます。[既存のインストールを切り替える](#switch-to-root-layout)で説明しているとおり、デバイスの行の **New token** か、デバイスのグループの登録トークンを使います。登録トークンで 2 回目に実行したときの動作は[多数のマシンを 1 つのコマンドで](#one-command-for-many-machines)をご覧ください。

後でエージェントをそのようなビルドに戻す場合は注意してください。[設定ファイルと古いエージェント](/reference/agent-config#older-agents) をご覧ください。

### トークンをプロセス一覧に出さない {#keeping-a-token-out-of-the-process-list}

`--token` や `--enroll-token` で渡したトークンはコマンドラインの一部であり、スクリプトの実行中、マシン上のほかのユーザーはプロセス一覧でコマンドラインを見られます。`sudo OVP_TOKEN=<token> sh ...` も同様です。sudo はトークンを引数として受け取るためです。スクリプト自身は、トークンを引数ではなく環境変数で `ovp-agent install` に渡します。

トークンをどのコマンドラインにも出さないようにするには、自分の環境変数に入れ、sudo にそれを引き継ぐよう指示します（sudo 1.8.21 以降）。

```sh
read -rs OVP_TOKEN && export OVP_TOKEN; echo
curl -fsSL https://mon.example.com/install.sh | sudo --preserve-env=OVP_TOKEN sh -s -- --hub https://mon.example.com
```

`read -s` は bash の機能です。`sh`、`dash`、BusyBox の `ash` では、端末のエコーを自分で無効にします。

```sh
stty -echo; read -r OVP_TOKEN; stty echo; echo
export OVP_TOKEN
```

root のシェルでは、`OVP_TOKEN` を export して sudo なしで `sh -s -- --hub ...` を実行します。`export OVP_TOKEN=<token>` と入力しても動作しますが、トークンがシェルの履歴に残ります。

### サービスマネージャー {#service-managers}

| システム | サービスの定義 | 実行ユーザー |
|---|---|---|
| systemd | `/etc/systemd/system/ovp-agent.service`（ハードニングのオプション付き）と、[アップグレードヘルパー](#upgrade-helper)のユニット `ovp-agent-upgrade.path` と `ovp-agent-upgrade.service` | 専用ユーザー `ovp-agent`。アップグレードヘルパーは `root` として動作します |
| OpenRC | `/etc/init.d/ovp-agent` | 専用ユーザー `ovp-agent` |
| procd（OpenWrt、単体のバイナリ） | `/etc/init.d/ovp-agent`（respawn 付き） | `root` |
| procd（OpenWrt、パッケージ） | パッケージ `omniviewplus-agent` の `/etc/init.d/omniviewplus`（respawn 付き） | `root` |
| launchd（macOS） | `/Library/LaunchDaemons/com.tsix2019.omniviewplus.agent.plist` | `root` |
| rc.d（FreeBSD） | `/usr/local/etc/rc.d/ovp_agent`。エージェントを `daemon(8)` の下で実行します。[FreeBSD](/guide/install-freebsd) を参照 | 専用ユーザー `ovp-agent` |

### ファイルの配置場所 {#where-the-files-go}

| システム | エージェントのバイナリ | 設定ファイル | 状態ディレクトリ |
|---|---|---|---|
| systemd | `/opt/ovp-agent/ovp-agent`、所有者は `root`（`/usr/local/bin/ovp-agent` としてもリンク） | `/etc/ovp-agent/config.yaml` | `/var/lib/ovp-agent`。アップグレードヘルパーのスプールは `/var/lib/ovp-agent/upgrade` |
| OpenRC | `/opt/ovp-agent/ovp-agent`、所有者はサービスユーザー（`/usr/local/bin/ovp-agent` としてもリンク） | `/etc/ovp-agent/config.yaml` | `/var/lib/ovp-agent` |
| procd（OpenWrt、単体のバイナリ） | `/usr/bin/ovp-agent` | `/etc/ovp-agent/config.yaml` | `/etc/ovp-agent`（再起動後も残るように） |
| procd（OpenWrt、パッケージ） | `/usr/bin/ovp-agent` | `/etc/config/omniviewplus`（UCI） | `/etc/omniviewplus` |
| launchd（macOS） | `/usr/local/bin/ovp-agent` | `/usr/local/etc/ovp-agent/config.yaml` | `/usr/local/var/ovp-agent` |
| rc.d（FreeBSD） | `/opt/ovp-agent/ovp-agent`、所有者はサービスユーザー（`/usr/local/bin/ovp-agent` としてもリンク） | `/usr/local/etc/ovp-agent/config.yaml` | `/var/db/ovp-agent` |

設定ファイルにはトークンが含まれるので、読めるのは `root` と、systemd と OpenRC ではサービスユーザーだけです。システムに対応するサービスマネージャーがない場合、`ovp-agent install` はメッセージを表示して停止します。その場合は、自分で用意したスーパーバイザーから `ovp-agent run` を実行してください。

### systemd のアップグレードヘルパー {#upgrade-helper}

v0.4 以降、systemd のインストールでは、エージェントのプログラムをサービスユーザーの手の届かないところに置きます。`/opt/ovp-agent` と `/opt/ovp-agent/ovp-agent` は `root` が所有し（モード `0755`）、`ovp-agent` として動作するエージェントはこれらを変更できません。配信されたアップグレードは、代わりに特権を持つヘルパーを通じて適用されます。

1. エージェントはいつもどおりアップグレードを検証し（[署名付きのアップグレード配信](/guide/update-checks#signed-push)を参照）、新しいバイナリ、`SHA256SUMS`、`SHA256SUMS.sig`、リクエストをスプール `<state_dir>/upgrade`（`/var/lib/ovp-agent/upgrade`、モード `0700`）に置きます。
2. `ovp-agent-upgrade.path` がリクエストを検知し、root の oneshot である `ovp-agent-upgrade.service` を起動します。このユニットは何よりも先に、`sh` と `stat` で、`/opt/ovp-agent` とバイナリが root の所有で、シンボリックリンクではなく、root だけが書き込めることを確認します。そうでなければ実行を拒否します。
3. インストール済みの root 所有のバイナリを `ovp-agent upgrade-helper` として実行します。ヘルパーはスプール内の何も信頼しません。組み込みのキーで署名を検証し、このマシン用の、要求されたとおりの新しいバージョンのファイルだけを受け入れ、それを `/opt/ovp-agent` にコピーしてコピーしたもののハッシュを確認し、そのうえでバイナリを置き換え、古いものを `ovp-agent.bak` として残します。
4. エージェントは新しいバージョンで再起動します。その確定、または 60 秒以内にハブの承認がなかった場合のロールバックも、同じようにヘルパーを通じて行われます。

ヘルパーのユニットはネットワークを持たず、ケーパビリティは `CAP_DAC_OVERRIDE`（スプールに入るため）だけで、書き込めるのは `/opt/ovp-agent` と状態ディレクトリだけです。ヘルパーにはリリースキーが必要です。systemd でインストールした開発ビルド（プレースホルダーのキー）はアップグレードの配信をまったく受け取らず、ヘルパーはそれをインストールするリクエストをすべて拒否します。

OpenRC と Windows は以前の配置のままで、サービスアカウントがプログラムのディレクトリを所有し、自分でバイナリを置き換えます（[エージェントを root として実行する](#root-and-force)を参照）。procd と launchd はもともとエージェントを root として実行するので、変更はありません。

#### 既存のインストールを切り替える {#switch-to-root-layout}

これは、最初の公開リリースである v0.4.0 より前の開発ビルドから systemd でインストールしたエージェントにだけ当てはまります。そのようなエージェントは、アップグレードが配信されても古い配置のままです。配信されたアップグレードが配置を変えることはありません。切り替えるには、まずハブを v0.4.0 以降にアップグレードし、そのマシンでインストールコマンドをもう一度実行します。スクリプトにはトークンが必要ですが、ここでは **Add device** のコマンドは誤りです。新しいデバイスが作られ、マシンが 2 回表示されてしまいます。代わりに次のどちらかを使ってください。

- **Settings → Devices** のデバイスの行にある **New token**。このデバイスに新しいトークンを発行し、それを含むインストールコマンドを表示します。古いトークンはすぐに使えなくなるので、マシンで新しいコマンドを実行するまでエージェントは切断されたままです。すぐに実行してください。
- デバイスの現在のグループの登録トークンを `--enroll-token` で使います。ハブはフィンガープリントでマシンを認識し、デバイスを維持します。トークンの使用回数を 1 回消費します（[多数のマシンを 1 つのコマンドで](#one-command-for-many-machines)を参照）。

このページでインストールコマンドをもう一度実行するよう書いている箇所はすべて同様です。スクリプトはハブからエージェントをダウンロードして検証し、その `install` を実行します。`install` は次のことを行います。

- `/opt/ovp-agent` を root の所有にして `0755` に設定し、そのうえでエージェント自身がそこに残すもの（`ovp-agent.bak`、`ovp-agent.failed`、一時ファイル）だけを削除します。バイナリは root が所有する新しいコピーに置き換えます。
- シンボリックリンクをたどらずに、サービスユーザー用のスプール `<state_dir>/upgrade` を作成します。
- 2 つのヘルパーのユニットを書き込んで有効にし、エージェントを再起動します。

`--dry-run` ではそのことが「make /opt/ovp-agent and the binary root's, and register the upgrade helper units」と表示されます。`/opt/ovp-agent` にそれ以外のもの、たとえば中断された `ovp-agent update` が残した `.ovp-update-*` ディレクトリがある場合、インストールはそれを名指しして停止し、手動で安全に削除する手順を示します。その手順を行ってから、もう一度インストールを実行してください。

- **`/opt/ovp-agent` の所有者を手動で変更しないでください**（たとえば `chown -R root` で）。インストールコマンドをもう一度実行してください。インストールコマンドは、サービスユーザーがシンボリックリンクに差し替えられるものを一切たどらずにディレクトリを変換し、自分が作成していないものを拒否し、スプールとユニットを設定します。`chown` ではこれらは行われません。
- **root 所有の配置になったマシンで、v0.4.0 より前の開発ビルドのハブのインストールコマンドを実行しないでください。** 古いインストーラーは `/opt/ovp-agent` をサービスユーザーに戻します。するとヘルパーのユニットは実行を拒否し（ジャーナルには `/opt/ovp-agent` は root の所有でなければならないと記録されます）、現在のインストールコマンドを再実行するまで、配信されたアップグレードは止まります。

#### トラブルシューティング {#troubleshooting}

```sh
systemctl status ovp-agent-upgrade.path ovp-agent-upgrade.service
journalctl -u ovp-agent-upgrade
```

ヘルパーはすべてのリクエストとその結果をログに記録します。ヘルパーが 2 分以内に応答しない配信は「the upgrade helper did not answer within 2 minutes」で失敗します。

パスユニットがヘルパーを起動するのは 1 分間に最大 10 回で、ヘルパーのサービスが受け付ける起動も 1 分間に最大 10 回です。エージェントはアップグレード、確定、ロールバックごとに 1 つのリクエストしか書かないので、これらの上限に達するのは、スプールがあふれたり壊れたりしたとき、たとえば所有者やモードが変更されたときだけです。そうなるとユニットは `trigger-limit-hit` または `start-limit-hit` で失敗し、配信されたアップグレードは止まります。締め出されている間は、ヘルパーがすでに行ったアップグレードも確定できません。エージェントはバックアップを保持し、それ以降の配信はアップグレードではなくエージェントの再起動だけを行い、エージェントは再び確定を試みます。復旧するには、原因を取り除き（インストールコマンドの再実行でスプールは修復されます）、1 分待ってから次を実行します。

```sh
systemctl reset-failed ovp-agent-upgrade.path ovp-agent-upgrade.service
systemctl start ovp-agent-upgrade.path
```

`systemctl cat ovp-agent-upgrade.path` にも同じ手順が書かれています。その 1 分以内に `reset-failed` だけを実行しても上限は解除されません。

### エージェントを root として実行する {#root-and-force}

バイナリの所有者はサービスマネージャーによって異なります。

- **systemd（v0.4 以降）：** `/opt/ovp-agent` とバイナリは root が所有するので、インストール済みのバイナリを root として実行できます。`install`、`uninstall`、`update`、`diagnose` は `sudo /opt/ovp-agent/ovp-agent ...` で動作します。
- **OpenRC、および v0.4 より前に作成されて切り替えていない systemd のインストール：** エージェントが自分でアップグレードできるように、`/opt/ovp-agent` とその中のバイナリは `ovp-agent` サービスユーザーが所有します。これは、エージェントのサービスを乗っ取った攻撃者がそのバイナリを置き換えられることも意味し、その後 root がそれを実行すると、置き換えられたものが root として動作します。そこでは、インストール済みのバイナリを決して root として実行しないでください。

これを防ぐため、`ovp-agent install`、`ovp-agent uninstall`、`ovp-agent update`、`ovp-agent diagnose` は、root として起動されたとき、自身が実行されているファイルを確認します（`diagnose` には root は不要ですが、同じバイナリを実行します）。ファイルとそのディレクトリは root が所有し、グループやほかのユーザーが書き込めない必要があります。そうでなければ、コマンドは理由を説明して停止します。OpenRC と、切り替えていない systemd のインストールでは、インストール済みの `/opt/ovp-agent/ovp-agent` は設計上この確認を決して通りません。systemd では、拒否のメッセージがインストールコマンドの再実行を案内し、それによってインストールは root 所有の配置に[切り替わります](#switch-to-root-layout)。代わりに次の方法を使ってください。

- サービスをインストール、再インストール、修復するには、インストールスクリプトをもう一度実行します。スクリプトは新しいコピーをダウンロードして検証し、root が所有するそのコピーを実行します。
- アンインストールには `install.sh --uninstall`（後述）を使います。スクリプトはサービスを自分で停止して削除し、インストール済みのバイナリは決して実行しません。
- OpenRC でコマンドラインからアップグレードするには、バイナリを所有するサービスユーザーとして更新を実行し、サービスを再起動します：`sudo -u ovp-agent /opt/ovp-agent/ovp-agent update`、続けて `rc-service ovp-agent restart`。パネルから配信されるアップグレードにはどちらも不要です。
- 診断するには、`diagnose` もサービスユーザーとして実行します：`sudo -u ovp-agent /opt/ovp-agent/ovp-agent diagnose`。systemd でサービスから見えるものを確認する方法もこれです。

フルパス `/opt/ovp-agent/ovp-agent` を指定してください。RHEL などのシステムでは、`sudo` はコマンドを `secure_path` の中でしか探さず、そこに `/usr/local/bin` は含まれません。`sudo` がインストールされていない場合は、代わりに `su -s /bin/sh ovp-agent -c '<command>'` を使います。サービスユーザーにはログインシェルがないので、`su` には `-s /bin/sh` が必要です。`doas` が root を許可するよう設定されていれば `doas -u ovp-agent <command>` も使えますが、既定ではたいてい許可されていません。

`--force` は拒否を警告に変えます。これは自分で確認したバイナリのためのものです。たとえば、ダウンロードして `SHA256SUMS` で検証し、自分のユーザーで展開したリリースで、ファイルが root ではなく自分の所有になっている場合です。インストール済みのバイナリには使わないでください。

この確認はバイナリの中で実行されるので、すでに置き換えられたバイナリを止めることはできません。ここで説明しているコマンドとスクリプトが、サービスユーザーのファイルを決して root として実行しないことを保証するものです。procd ではエージェントは root として動作し、バイナリとそのディレクトリは root が所有するので、確認は通ります。macOS でも `/usr/local/bin` を root が所有していれば同様です。root が所有し `admin` グループが書き込める `/usr/local/bin` も受け入れます。`admin` のメンバーはいずれにしても root になれるためです。ただし、Intel Mac で Homebrew を使っている場合、`/usr/local/bin` は通常 Homebrew をインストールしたユーザーが所有しています。その場合、確認はインストール済みのバイナリを拒否するので、エージェントは `install.sh --uninstall` で削除してください。このユーザーは launchd が root として実行するバイナリを置き換えられることに注意してください。

### アンインストール {#uninstall}

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --uninstall
```

スクリプトはサービスマネージャー（`systemctl`、`rc-service` と `rc-update`、OpenWrt の init スクリプト、または `launchctl`）でサービスを停止して削除し、そのうえでバイナリと `/opt/ovp-agent` を削除します。systemd では、先にアップグレードヘルパーのユニットを停止して削除します。インストール済みの `ovp-agent` は実行しません。root が所有する `/opt/ovp-agent`（v0.4 以降の systemd）は、その中のディレクトリにほかのアカウントが書き込めない限り直接削除します。書き込める場合、スクリプトはそれを名指しして停止します。OpenRC と、切り替えていない systemd のインストールでは、root が `/opt/ovp-agent` の中をたどることはありません。サービスユーザーがそれを所有しており、削除中に中のディレクトリをシンボリックリンクに差し替えられるためです。代わりに、スクリプトは中身を `ovp-agent` ユーザーとして（`su` を通じて）削除するので、差し替えられたリンクが届くのは、そのユーザーがもともと削除できるファイルだけです。その後、root が空になったディレクトリを削除します。サービスユーザーが削除できないファイルなど、何かが残った場合、スクリプトはそれを名指しして停止するので、手動で削除してください。`su` がない場合も同じように停止します。ディレクトリを手動で削除するには、先に `ovp-agent` ユーザーのすべてのプロセスを終了させて（`pkill -KILL -u ovp-agent` の後、`pgrep -u ovp-agent` が何も表示しないことを確認）root として削除するか、`ovp-agent` ユーザーとして空にし（このユーザーは空にできるだけで、削除はできません）、その後 root として `rmdir /opt/ovp-agent` を実行します。それらのプロセスがまだ動いている可能性がある間は、単純な `sudo rm -rf /opt/ovp-agent` を実行しないでください。シンボリックリンクの競合が再び起こりうるためです。

パッケージをインストールした OpenWrt では、スクリプトはサービス `/etc/init.d/omniviewplus` を停止し、opkg または apk でパッケージを削除し、続いて OmniViewPlus のフィード、そのキー、`/etc/sysupgrade.conf` に追加した行、そして隣にある単体のバイナリのインストールを削除します。OpenWrt では、新しくインストールしたときに同じデバイスになるように、`/etc/config/omniviewplus`、`/etc/omniviewplus`、`/etc/ovp-agent` を残します。`--uninstall --purge` はそれらもデバイストークンごと削除します。OpenWrt のページの [アンインストール](/guide/install-openwrt#uninstall) をご覧ください。

### OpenWrt のパッケージへ移行する {#openwrt-package}

v0.5.0 以降、OpenWrt にはパッケージ `omniviewplus-agent` があります。設定は `/etc/config/omniviewplus` で行い、サービス `/etc/init.d/omniviewplus` として動作し、状態を `/etc/omniviewplus` に保存します。このスクリプトに `--no-feed` を付けて、以前のバージョンのこのスクリプトで、または `ovp-agent install` でセットアップしたエージェントは、代わりに `/etc/init.d/ovp-agent` と `/etc/ovp-agent` を使います。エージェントが 2 つあるとルーターが 2 回報告されるので、`/etc/init.d/ovp-agent` が有効か動作中の間、パッケージのサービスは起動しません。理由は `logread -e omniviewplus` で確認できます。

移行はインストールスクリプトが行います。ルーターで、同じ `--hub` を指定し、`--no-feed` を付けずにもう一度実行してください。ルーターはデバイストークンを保持しているので、トークンは不要です。スクリプトは古いサービスを停止して無効にし、`state.json` と `machine-id` を `/etc/omniviewplus` にコピーし、`/etc/ovp-agent/config.yaml` の名前を `config.yaml.replaced-by-package` に変え、パッケージをインストールします。失敗した場合は古いインストールを元に戻します。フラッシュが両方を置くには小さすぎる場合の対処を含む詳細は、[スクリプトでのインストールからの移行](/guide/install-openwrt#from-script-install) にあります。

代わりに手動で移行し、デバイスとその履歴を維持するには、パッケージをインストールする前に次を実行します。

```sh
/etc/init.d/ovp-agent stop
mkdir -p /etc/omniviewplus
for f in state.json machine-id; do
  [ -f /etc/ovp-agent/$f ] && cp -p /etc/ovp-agent/$f /etc/omniviewplus/
done
/usr/bin/ovp-agent uninstall
```

`ovp-agent uninstall` は `/etc/init.d/ovp-agent` と `/usr/bin/ovp-agent` を削除し、`/etc/ovp-agent` は残します。続いてパッケージをインストールし、以前と同じハブのアドレスを指定します。保存されたトークンはそのアドレスにしか使えないためです。

```sh
uci set omniviewplus.main.hub='https://mon.example.com'
uci set omniviewplus.main.enabled='1'
uci commit omniviewplus
/etc/init.d/omniviewplus restart
```

`/etc/ovp-agent/config.yaml` に `token:` の行がある場合、エージェントは登録トークンではなくデバイストークンを使っていました。`uci set omniviewplus.main.token=...` で同じ値も設定してください。パネルでデバイスがオンラインと表示されたら、`/etc/ovp-agent` を削除します。

パッケージがすでにインストールされている場合、バイナリはパッケージのものになっているので、`ovp-agent uninstall` は実行を拒否します。上記のとおり `state.json` と `machine-id` をコピーし、古いサービスを手動で削除してから、パッケージのサービスを起動します。

```sh
/etc/init.d/ovp-agent stop
/etc/init.d/ovp-agent disable
rm /etc/init.d/ovp-agent
/etc/init.d/omniviewplus start
```

パッケージは x86_64、aarch64、FPU 付きの ARMv7、mipsel、mips、riscv64、SSE2 付きの 32 ビット x86（`x86/generic` ターゲット）向けにビルドされています。`bcm53xx`（Netgear R7000、ASUS RT-AC68U など）のような FPU のない ARMv7 ターゲットや、`x86/legacy` と `x86/geode` ターゲット向けのものはありません。これらのプロセッサではエージェントのバイナリが動作しないためです。エージェントのバイナリはフラッシュを約 11 MB 使います。パッケージフィードにあるのはこれらのパッケージアーキテクチャの一部だけで、一覧は [OpenWrt のページ](/guide/install-openwrt#supported-versions)にあります。

## Windows のエージェント {#agent-on-windows}

管理者として PowerShell を開き、**Add device** が Windows 用に表示するコマンドを実行します。コマンドは次のようになります（パネルがハブのアドレスとトークンを埋め込みます）。

```powershell
& ([scriptblock]::Create((irm https://mon.example.com/install.ps1))) -Hub https://mon.example.com -Token <token>
```

スクリプトはエージェントを `%ProgramFiles%\OmniViewPlus\agent\` にインストールし、Windows サービス `OmniViewPlusAgent` を登録します。設定ファイルと状態ディレクトリは `%ProgramData%\OmniViewPlus\agent\` の下にあります。`install.sh` と同じ機能を、PowerShell 形式のパラメーター `-Hub`、`-Token`、`-EnrollToken`、`-Name`、`-GithubMirror`、`-NoService`、`-ProbeWrite`、`-Uninstall`、`-DryRun` で提供します。Windows のエージェントは amd64 と arm64 向けにビルドされています。チェックサムは `install.sh` と同じ方法で検証されます。

`-ProbeWrite` は `--probe-write` に相当します。複数ステップのプローブに書き込みリクエストの送信を許可し、`-ProbeWrite:$false` で再び無効にし、省略すると保存された選択を維持します。`-NoService` と組み合わせると効果はなく、スクリプトは警告します。代わりに `config.yaml` で `probe_write` を設定してください。Windows PowerShell 5.1 は、`powershell -File install.ps1` で起動したスクリプトに `-ProbeWrite:$false` を渡せません。上のようにスクリプトブロックとして実行するか、PowerShell 7 を使ってください。

サービスは専用の仮想アカウント `NT SERVICE\OmniViewPlusAgent` として動作します。このアカウントは Windows が管理し、ほかのサービスと共有されることはありません。このアカウントはセルフアップグレードに必要なプログラムのディレクトリの変更、設定ファイルの読み取り、状態ディレクトリへの書き込みができます。一般ユーザーはどれもできません。`LocalService` として動作していた以前のバージョンのエージェントの上に再インストールすると、サービスは新しいアカウントに移り、プログラムのディレクトリから `LocalService` の権限が削除されます。パネルから配信されたアップグレードはアカウントを変更しないので、そのようなエージェントは `install.ps1` をもう一度実行するまで `LocalService` として動作し続けます。

systemd のアップグレードヘルパーは Windows にはなく、配置は変わりません。サービスアカウントがプログラムのディレクトリを変更できるので、OpenRC と同じ規則が適用されます。管理者として実行したプロンプトでは、`ovp-agent.exe install`、`uninstall`、`update`、`diagnose` は、`--force` を付けない限り `%ProgramFiles%\OmniViewPlus\agent\` からの実行を拒否します（[エージェントを root として実行する](#root-and-force)を参照）。`diagnose` は管理者として実行していないプロンプトから実行してください。`config.yaml` を読めるのは管理者とサービスだけなので、空の設定を指定します：`& 'C:\Program Files\OmniViewPlus\agent\ovp-agent.exe' diagnose --config NUL`。再インストールや、ハブから最新のエージェントを取得するには、`install.ps1` をもう一度実行します。`-Uninstall` はサービスマネージャーを通じてサービスを停止して削除し、インストール済みの `ovp-agent.exe` は実行しません。

コマンドに入力したトークンは PowerShell の履歴に保存され、スクリプトブロックのログが有効な場合はイベントログにも記録されます。これを避けるには、先に環境変数に設定し、パラメーターを省略します。

```powershell
$env:OVP_TOKEN = Read-Host -Prompt 'device token'
& ([scriptblock]::Create((irm https://mon.example.com/install.ps1)))
```

## 多数のマシンを 1 つのコマンドで {#one-command-for-many-machines}

1. **Settings → Devices** で **New enrollment token** をクリックします。有効期間（日数、`0` は無期限）、最大使用回数（`0` は無制限）、新しいデバイスが参加するグループを指定できます。
2. すべてのマシンで `--enroll-token` を付けたコマンドを使います。

   ```sh
   curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --enroll-token <token>
   ```

最初の接続時に、ハブはデバイスを作成し、専用のデバイストークンを発行します。エージェントはそれを状態ディレクトリに保存します。ハブはフィンガープリントでマシンを認識するので、1 台のマシンでコマンドを 2 回実行しても 2 つ目のデバイスは作られません。ハブがすでに知っているマシンでもう一度実行するには、デバイスの現在のグループの使用可能なトークン（期限切れでなく、使用回数が残っているもの）が必要で、新しいマシンの登録と同じようにトークンの使用回数を 1 回消費します。使い切ったトークン、期限切れのトークン、別のグループのトークンは拒否され、エージェントは 5 分ごとにしか再試行しません。デバイスを別のグループに移した場合は、そのグループのトークンを使ってください。

## インストールを確認する {#check-an-installation}

```sh
ovp-agent version    # version and contact information
ovp-agent diagnose   # one collection run of every collector, and what this platform does not support
```

メトリクスが表示されないときは、まず `ovp-agent diagnose` を実行してください。systemd と OpenRC では、サービスと同じものを見るためにサービスユーザーとして実行します：`sudo -u ovp-agent /opt/ovp-agent/ovp-agent diagnose`。自分のユーザーはトークンを含む設定ファイルを読めないので、そのユーザーで実行する場合は `diagnose` に空の設定を指定します：`ovp-agent diagnose --config /dev/null`。`diagnose` にトークンは不要です。設定ファイルでコレクターを指定している場合は `--collectors` を付けてください。root として実行すると、サービスユーザーのバイナリは拒否されます（[エージェントを root として実行する](#root-and-force)を参照）。エージェントの設定は[エージェントの設定](/reference/agent-config)で説明しています。

## Docker を使わないハブ {#hub-without-docker}

### systemd のインストールスクリプトで {#with-the-systemd-install-script}

リポジトリには `deploy/install-hub.sh` があり、Linux（amd64、arm64、armv7）に `ovp-hub` を systemd のサービスとしてインストールします。ブランチからではなく、必ずリリースタグ（ここでは `v0.5.0`。最新のリリースを使ってください）からダウンロードし、内容を読んでから root として実行します。

```sh
curl -fsSLO https://raw.githubusercontent.com/tsix2019/omniviewplus/v0.5.0/deploy/install-hub.sh
less install-hub.sh
sudo sh install-hub.sh
```

スクリプトは最新のリリースをダウンロードして検証し（後述）、データディレクトリ `/var/lib/ovp-hub` とともに `/opt/ovp-hub` にインストールし、`ovp-hub` ユーザーを作成して、`ovp-hub` サービスを起動します。設定は `/etc/ovp-hub/ovp-hub.env` に書きます。スクリプトはこのファイルをコメントアウトされた例とともに作成します。編集した後はサービスを再起動してください。スクリプトをもう一度実行するとアップグレードされます。オプションは次のとおりです。

| オプション | 意味 |
|---|---|
| `--github-mirror URL` | GitHub のダウンロード URL のプレフィックス。リリースは引き続き `api.github.com` で調べ、署名の検証も必要です（後述） |
| `--version X.Y.Z` | 最新ではなく、このリリースをインストールします。先頭の `v` は付けてもかまいません。`api.github.com` に到達できない場合、`--github-mirror` とともに必要です |
| `--uninstall` | サービスとプログラムのファイルを停止して削除します。`/opt/ovp-hub` は `ovp-hub` ユーザーの所有なので、スクリプトは中身をそのユーザーとして削除し、空になったディレクトリを root として削除します。削除できなかったものは名指しします |
| `--purge` | `--uninstall` と組み合わせて使います：データディレクトリも同じ方法で削除し、設定ディレクトリ `/etc/ovp-hub` 全体（`ovp-hub.env` の隣に置いた証明書、キー、その他のファイルを含む）も削除します |
| `--dry-run` | 何も変更せず、実行する内容を表示します。ミラーからのインストールで、このホストの OpenSSL が署名を検証できるかどうかも表示します |

スクリプトが終わったら、`http://<this-host>:4399` を開いて管理者を作成します。セットアップウィザードはワンタイムのセットアップコードを求めます：`sudo cat /var/lib/ovp-hub/setup-code`、または `journalctl -u ovp-hub` の `setup_code=` を含む行です。スクリプトは終了時に両方の場所を表示します。管理者が作成されるまで、再起動のたびに新しいコードが作られます。[よくある質問](/ja/guide/faq)をご覧ください。

#### スクリプトがリリースを検証する方法 {#hub-signature}

1. `--version` でリリースを指定しない限り、`https://api.github.com/repos/tsix2019/omniviewplus/releases/latest` に最新のリリースタグを問い合わせます。ミラーは通さず、常に直接問い合わせます。ミラーなしで API に到達できない場合は、警告を出し、代わりに `releases/latest` に載っている最新のハブのアーカイブを使います。ミラーありの場合は停止して `--version` を求めます。
2. そのリリースの `SHA256SUMS` と `SHA256SUMS.sig` を（指定があればミラーを通じて）ダウンロードし、スクリプトに埋め込まれたリリースキーで、`openssl pkeyutl -verify -rawin` を使って Ed25519 の署名を検証します。これには OpenSSL 3.0 以降が必要です。`openssl` を信頼する前に、スクリプトは組み込みのテスト用署名でそれを確認します。
3. `SHA256SUMS` には、手順 1 のリリースの `ovp-hub_<version>_linux_<arch>.tar.gz` がそのとおりに載っている必要があります。そのため、ミラーが代わりに古い署名済みリリースを渡すことはできません。
4. アーカイブはその SHA-256 の行と一致する必要があります。

署名を確認できない場合の動作は次のとおりです。

| 状況 | `--github-mirror` なし | `--github-mirror` あり |
|---|---|---|
| スクリプトにまだ本物のリリースキーがない（プレースホルダー） | 「no release key is embedded in this script; skipping the SHA256SUMS signature check」とログに出し、github.com から HTTPS で SHA-256 を確認してインストールします | 「release key not set」で拒否します。メンテナーが本物のキーを生成するまで、ミラーからのインストールはできません |
| `openssl` がない、または 3.0 より古い（OpenSSL 1.1.1 には `-rawin` がありません：Debian 11、Ubuntu 20.04、RHEL 8 とその再ビルド版。BusyBox と slim イメージには入っていません） | 警告を出し、SHA-256 だけを確認します | 拒否し、回避策を示します（後述）。確認をスキップするオプションはありません |
| 署名が一致しない | 拒否します | 拒否します |

OpenSSL 3 は、Debian 12、Ubuntu 22.04 以降、RHEL 9 では既定でインストールされています。Alpine 3.17 以降では、先に `apk add openssl` を実行してください。

検証できないホストでミラーからインストールする場合の回避策は、`--github-mirror` なしで実行する、OpenSSL 3.0 以降をインストールまたはアップグレードする、または別のマシンで手動で検証してアーカイブを手動でインストールする、のいずれかです。手動の手順は次のとおりです。

1. OpenSSL 3 のあるマシンで、リリースの `SHA256SUMS`、`SHA256SUMS.sig`、`ovp-hub_<version>_linux_<arch>.tar.gz` をダウンロードします。リリースの公開鍵を `release-key.pem` として保存します。`install-hub.sh` はミラーからではなく、信頼するリポジトリから取得してください。鍵は `# BEGIN OVP RELEASE KEY` と `# END OVP RELEASE KEY` の間にある `RELEASE_KEY_PEM` の値です。シェルの引用符（`RELEASE_KEY_PEM='` と閉じの `'`）を取り除き、ファイルに `-----BEGIN PUBLIC KEY-----` から `-----END PUBLIC KEY-----` までの行だけが入るようにします。次のコマンドでできます。

   ```sh
   sed -n "/^RELEASE_KEY_PEM='/,/-----END PUBLIC KEY-----'/{s/^RELEASE_KEY_PEM='//;s/'\$//;p;}" install-hub.sh > release-key.pem
   ```

   リリースタグのチェックアウトでは、`go run ./internal/ghrelease/cmd/relsign pem > release-key.pem` でも同じファイルを書き出せます。
2. 署名を検証し、一覧に目的のバージョンが載っていることを確認し、アーカイブを確認します。

   ```sh
   openssl base64 -d -A -in SHA256SUMS.sig -out SHA256SUMS.sig.bin
   openssl pkeyutl -verify -pubin -inkey release-key.pem -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig.bin
   grep ' ovp-hub_<version>_linux_<arch>.tar.gz$' SHA256SUMS
   sha256sum --check --ignore-missing SHA256SUMS
   ```

   `pkeyutl` は「Signature Verified Successfully」と表示して終了ステータス 0 で終わり、`sha256sum` はアーカイブを `OK` と報告する必要があります。いずれかが失敗したら中止してください。
3. アーカイブと `SHA256SUMS` をハブのマシンにコピーします。そこで root として、それらのあるディレクトリで、`<version>` と `<arch>` を置き換えて、下のブロックをまとめて実行します。括弧によりサブシェルで実行されるので、`set -e` は、シェルを閉じることなく最初に失敗したコマンドでブロックを止めます。ブロックはアーカイブを新しい一時ディレクトリにコピーし、そのコピーの SHA-256 を `SHA256SUMS` と照合し、同じコピーを展開するので、確認したファイルがそのままインストールされます。アーカイブに `ovp-hub` または `deploy/ovp-hub.service` がない場合は停止し、一時ディレクトリは最後に削除されます。初回のインストールでは次のとおりです。

   ```sh
   (
   set -e
   f=ovp-hub_<version>_linux_<arch>.tar.gz
   [ ! -e /opt/ovp-hub ] || { echo "/opt/ovp-hub exists: use the upgrade steps" >&2; exit 1; }
   x=$(mktemp -d)
   trap 'rm -rf "$x"' EXIT
   cp "$f" "$x/$f"
   line=$(grep " $f\$" SHA256SUMS)
   printf '%s\n' "$line" | (cd "$x" && sha256sum -c -)
   tar -xzf "$x/$f" -C "$x"
   [ -f "$x/ovp-hub" ] && [ -f "$x/deploy/ovp-hub.service" ] || { echo "$f lacks ovp-hub or deploy/ovp-hub.service" >&2; exit 1; }
   id ovp-hub >/dev/null 2>&1 || useradd --system --user-group --home-dir /var/lib/ovp-hub --no-create-home --shell /usr/sbin/nologin ovp-hub
   mkdir -p /opt/ovp-hub /etc/ovp-hub /var/lib/ovp-hub
   chmod 0700 /var/lib/ovp-hub
   chown ovp-hub:ovp-hub /var/lib/ovp-hub
   install -m 0755 -o ovp-hub -g ovp-hub "$x/ovp-hub" /opt/ovp-hub/ovp-hub
   if [ -d "$x/agents" ]; then cp -R "$x/agents" /opt/ovp-hub/agents; fi
   chown -R -h ovp-hub:ovp-hub /opt/ovp-hub
   ln -sf /opt/ovp-hub/ovp-hub /usr/local/bin/ovp-hub
   install -m 0644 "$x/deploy/ovp-hub.service" /etc/systemd/system/ovp-hub.service
   systemctl daemon-reload
   systemctl enable --now ovp-hub.service
   )
   ```

   `useradd` のない Alpine では、`addgroup -S ovp-hub` と `adduser -S -D -H -h /var/lib/ovp-hub -s /sbin/nologin -G ovp-hub ovp-hub` でユーザーを作成します。設定は上記と同じく `/etc/ovp-hub/ovp-hub.env` に書きます（モード `0640`、所有者 `root:ovp-hub` で作成します）。

   既存のインストールを手動でアップグレードするときは、決して `/opt/ovp-hub` に直接コピーしないでください。サービスユーザーがそれを所有しており、そこにシンボリックリンクを置いた可能性があり、`cp` や `install` はそれをたどってしまいます。スクリプトと同じようにしてください。隣にある root 所有のディレクトリでファイルを準備し、名前の変更で移動し、新しい systemd のユニットをインストールします。

   ```sh
   (
   set -e
   f=ovp-hub_<version>_linux_<arch>.tar.gz
   x=$(mktemp -d)
   trap 'rm -rf "$x"' EXIT
   cp "$f" "$x/$f"
   line=$(grep " $f\$" SHA256SUMS)
   printf '%s\n' "$line" | (cd "$x" && sha256sum -c -)
   tar -xzf "$x/$f" -C "$x"
   [ -f "$x/ovp-hub" ] && [ -f "$x/deploy/ovp-hub.service" ] || { echo "$f lacks ovp-hub or deploy/ovp-hub.service" >&2; exit 1; }
   stage=$(mktemp -d /opt/.ovp-hub-stage.XXXXXX)
   trap 'rm -rf "$x" "$stage"' EXIT
   install -m 0755 -o ovp-hub -g ovp-hub "$x/ovp-hub" "$stage/ovp-hub"
   mv -fT "$stage/ovp-hub" /opt/ovp-hub/ovp-hub
   if [ -d "$x/agents" ]; then
     cp -R "$x/agents" "$stage/agents"
     chown -R -h ovp-hub:ovp-hub "$stage/agents"
     if [ -e /opt/ovp-hub/agents ] || [ -L /opt/ovp-hub/agents ]; then
       mv -T /opt/ovp-hub/agents "$stage/old-agents"
     fi
     mv -T "$stage/agents" /opt/ovp-hub/agents
   fi
   install -m 0644 "$x/deploy/ovp-hub.service" /etc/systemd/system/ovp-hub.service
   systemctl daemon-reload
   systemctl restart ovp-hub.service
   )
   ```

   ハブをインストールした後は、`ovp-hub update` がミラーを通す場合も含めて組み込みのキーでリリースを検証するので、この手順が必要なのは初回のインストールだけです。

この確認は、ミラーとダウンロード内容の改変を防ぎます。動作する OpenSSL 3 のないホストがミラーなしでインストールする場合は保護されません。その場合、スクリプトは v0.4 より前と同じく github.com への HTTPS と SHA-256 に頼り、警告でそのことを伝えます。それが問題になる場合は、OpenSSL 3 をインストールするか、手動で検証してください。

### 手動で {#by-hand}

1. [リリースページ](https://github.com/tsix2019/omniviewplus/releases)から `ovp-hub_<version>_<os>_<arch>.tar.gz`（Windows は `.zip`）と `SHA256SUMS` をダウンロードします。ハブは Linux（amd64、arm64、armv7）、Windows（amd64）、macOS（amd64、arm64）向けにビルドされています。
2. ダウンロードしたファイルを検証します。

   ```sh
   sha256sum --check --ignore-missing SHA256SUMS
   ```

3. 展開してハブを起動します。既定のデータディレクトリには書き込み権限が必要です。root でない場合は別のディレクトリを選んでください。

   ```sh
   ./ovp-hub serve --data-dir ./data
   ```

   管理者が作成されるまで、ハブは起動時にワンタイムのセットアップコードをログに出力し（`setup_code=` を含む行）、データディレクトリの `setup-code`（ここでは `./data/setup-code`）に書き込みます。セットアップウィザードはこれを求めます。

アーカイブには、すべてのアーキテクチャのエージェントを含む `agents/` ディレクトリも入っています。ハブは起動時にこれを取り込むので、インストールスクリプトはハブからエージェントをダウンロードできます。これらのエージェントには署名付きの一覧が付いていません。[ハブが署名付きの一覧を取得する場所](/guide/update-checks#signed-list) をご覧ください。

リリースには `SHA256SUMS` の Ed25519 署名である `SHA256SUMS.sig` も含まれています。`ovp-hub update`、`ovp-agent update`、`install-hub.sh`、そして v0.4 以降はアップグレードの配信を受けるエージェントがこれを検証します。手動で検証するには[スクリプトがリリースを検証する方法](#hub-signature)に従ってください。エージェントのインストールスクリプトは検証しません。

既定では、ハブは `:4399` で待ち受け、Linux ではデータを `/var/lib/ovp-hub` に保存します。変更するには[ハブの設定](/reference/hub-config)を、systemd のユニットと nginx のリバースプロキシの例はリポジトリの [`deploy/` ディレクトリ](https://github.com/tsix2019/omniviewplus/tree/main/deploy)をご覧ください。

リバースプロキシの背後では、ハブに `OVP_PUBLIC_URL` と `OVP_TRUSTED_PROXIES` が必要で、プロキシは `/ws/agent` での WebSocket のアップグレードを許可し、`/api/v1/stream` をバッファリングしないようにする必要があります。[リバースプロキシの背後で使う](/ja/guide/install-docker#behind-a-reverse-proxy)をご覧ください。
