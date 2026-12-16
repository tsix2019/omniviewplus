# よくある質問 {#faq}

::: info 機械翻訳
このページは英語版をもとに機械翻訳した下書きで、まだネイティブスピーカーの校正を受けていません。誤りを見つけたら GitHub で修正を提案してください（[翻訳ガイド](https://github.com/tsix2019/omniviewplus/blob/main/CONTRIBUTING.md#translations)）。
:::

## リモートターミナルやファイルマネージャー、マシンでコマンドを実行する方法はありますか？ {#is-there-a-remote-terminal-a-file-manager-or-a-way-to-run-commands-on-my-machines}

ありません。今後も追加しません。エージェントはメトリクスを報告し、設定されたプローブを実行するだけで、ハブから送られたコマンドは実行しません。監視エージェントに組み込まれたリモートシェルはまさに攻撃者が狙うものであり、それを備えたツールはリモートアクセス型トロイの木馬として悪用されてきました。この機能を持たないことで、悪用されうるコマンドの経路がなくなります。ハブから配信されるエージェントのアップグレードは別の経路です。v0.4 以降、エージェントはそれがプロジェクトのリリースキーで署名された新しいリリースである場合にのみインストールします（[署名付きのアップグレード配信](/guide/update-checks#signed-push)を参照）。そのため、ハブが独自のバイナリを配信することはできません。それでも、ハブはマシンを管理する存在なので、しっかり保護してください。

## どのポートを開ける必要がありますか？ {#which-ports-do-i-have-to-open}

ハブのポート（既定では `4399`）だけです。エージェントは WebSocket でハブへ外向きに接続し、エージェントのオプションの[ローカル Prometheus エンドポイント](/reference/agent-config#metrics)（`metrics_listen`）を有効にしない限り、どのポートでも待ち受けません。

## リバースプロキシの背後でハブを動かすには？ {#how-do-i-run-the-hub-behind-a-reverse-proxy}

すべてをポート `4399` にプロキシし、プロキシが WebSocket 接続（`/ws/agent`）を通し、イベントストリーム（`/api/v1/stream`）をバッファリングしないようにします。そのうえで次を設定します。

- `OVP_PUBLIC_URL` に外部アドレス。例：`https://mon.example.com`
- `OVP_TRUSTED_PROXIES` にプロキシのアドレス範囲。ハブがその `X-Forwarded-*` ヘッダーを信頼するようになります

リポジトリの [`deploy/` ディレクトリ](https://github.com/tsix2019/omniviewplus/tree/main/deploy)に nginx の例があります。ハブは `OVP_TLS_CERT` と `OVP_TLS_KEY` で自ら TLS を提供することもできます。詳細は[ハブの設定](/reference/hub-config)をご覧ください。

## ハブが信頼済みプロキシについての警告をログに出すのはなぜですか？ {#trusted-proxies-warning}

`OVP_TRUSTED_PROXIES` が空なので、ハブは `X-Forwarded-*` ヘッダーを無視し、各リクエストのアドレスをクライアントのものとして扱うためです。リバースプロキシの背後では、すべての訪問者がプロキシに見えます。サインインの失敗によるロックは全員を締め出し、ステータスページとシングルサインオンはすべての訪問者で 1 つのレート制限を共有します。ハブは次の 2 つの場合に、それぞれ起動ごとに最大 1 回警告します。

- 起動時、`OVP_PUBLIC_URL` が `https://` で始まるのに `OVP_TLS_CERT` が空の場合。これはハブの前のプロキシが TLS を処理していることを意味します：「public_url is https but the hub serves plain http and trusts no proxy」。
- `X-Forwarded-For` または `X-Forwarded-Proto` を含む最初のリクエストを受けたとき。送信元のアドレスとともに：「a request carried X-Forwarded-* headers, which are ignored because no proxy is trusted」。

ハブがプロキシの背後にある場合は、`OVP_TRUSTED_PROXIES` にプロキシのアドレスまたは範囲（同じマシンで動いているなら `127.0.0.1/32`）を設定して再起動します。そうでない場合、2 つ目の警告は、どこかのクライアントがそのヘッダーを自分で送ったことを意味します。これは誰にでもでき、ハブはそれを無視するので、警告も無視してかまいません。

## ハブで自己署名証明書を使っています。エージェントに信頼させるには？ {#my-hub-uses-a-self-signed-certificate-how-do-i-make-the-agent-trust-it}

`OVP_CA_FILE`（または `--ca-file`）でエージェントに CA 証明書を指定します。この証明書はシステム自身の証明書に加えて信頼されます。[エージェントの設定](/reference/agent-config)をご覧ください。

## エージェントをインストールしたのにデバイスがオフラインのままです。何を確認すればよいですか？ {#a-device-stays-offline-after-installing-the-agent-what-do-i-check}

1. マシンで `ovp-agent diagnose` を実行します。systemd や OpenRC では、サービスと同じものが見えるエージェントのサービスユーザーとして実行します：`sudo -u ovp-agent /opt/ovp-agent/ovp-agent diagnose`。自分のユーザーで実行する場合は `--config /dev/null` を付けます。設定ファイルを読めるのは root とサービスユーザーだけで、`diagnose` にトークンは不要です。OpenRC と、v0.4 より前に作成されてまだ切り替えていない systemd のインストールでは、root として実行しないでください。`install`、`uninstall`、`update` と同様に、root として実行した `diagnose` はそこにインストールされたバイナリを拒否します。そのバイナリはサービスユーザーが置き換えられた可能性があるためです。このバイナリに `--force` を付けないでください。[エージェントを root として実行する](/ja/guide/install-script#root-and-force)をご覧ください。v0.4 以降の systemd ではバイナリを root が所有するので `sudo /opt/ovp-agent/ovp-agent diagnose` も動作しますが、サービスが到達できるものをいちばん正確に示すのはやはりサービスユーザーです。出力されるのは、1 回分の収集結果、このプラットフォームでは提供できないメトリクス、ハードウェアの情報です。ハブには接続しないので、わかるのは収集が動いているかどうかであり、接続が動いているかどうかではありません。
2. エージェントのログを確認します（systemd では `journalctl -u ovp-agent`）。ハブがトークンを拒否した場合、エージェントはそれをログに記録し、5 分ごとにしか再試行しません。
3. マシンから `OVP_HUB` で指定したハブのアドレスに到達でき、ハブの証明書が信頼されていることを確認します（前の質問を参照）。
4. デバイストークンを再発行した、またはデバイスを削除した場合は、新しいトークンでインストールし直すか、設定を修正してからエージェントを再起動します。

## メトリクスに数値ではなく「Not supported」と表示されるのはなぜですか？ {#why-does-a-metric-show-not-supported-instead-of-a-number}

エージェントは、そのプラットフォームで提供できないメトリクスをハブに伝え、パネルはそれらをゼロではなく非対応として表示します。ロードアベレージは Windows では使えず、ディスクのビジー時間は Windows と macOS では使えません。温度、GPU、SMART、プール、コンテナ、サービスには、多くのマシンにはないハードウェア、ツール、権限が必要です。特にコンテナと SMART は、systemd ではインストール時に許可するまで非対応のままです（[コンテナと SMART データへのアクセス](/reference/agent-config#privileges)を参照）。`ovp-agent diagnose`（前の質問のとおりに実行）は、そのマシンで提供できないものとその理由を一覧にします。

## パスワードを忘れた、または認証アプリをなくしました。 {#i-forgot-my-password-or-lost-my-authenticator}

ハブのマシンでコマンドを実行できる人なら、コマンドラインからリセットできます。スクリプトでインストールした場合は、`ovp-hub` サービスユーザーとしてコマンドを実行します。

```sh
sudo -u ovp-hub /opt/ovp-hub/ovp-hub user reset-password <name>   # prints a one-time temporary password
sudo -u ovp-hub /opt/ovp-hub/ovp-hub user disable-totp <name>     # turns off two-step verification for that user
```

ハブが自分で更新できるように `/opt/ovp-hub` はサービスユーザーが所有しているため、サービスユーザーがバイナリを置き換えた可能性があります。そのため、root として実行した `ovp-hub update`、`user`、`backup`、`doctor` は、`--force` を付けない限りそのバイナリを拒否します。フルパス `/opt/ovp-hub/ovp-hub` を指定してください。RHEL などのシステムでは、`sudo` はコマンドを `secure_path` の中でしか探さず、そこに `/usr/local/bin` は含まれません。`sudo` を使わない場合は `su -s /bin/sh ovp-hub -c '<command>'`、または `doas` が root を許可するよう設定されていれば `doas -u ovp-hub <command>` を使います。

`reset-password` は一時パスワードを一度だけ表示し、そのユーザーのすべてのセッションを終了し、そのユーザー名のサインインのロックを解除し、次回のサインインで新しいパスワードを求めます。`disable-totp` もロックを解除します。どちらも、動作中のハブに対しても即座に反映されます。これらのコマンドはデータディレクトリを直接開くので、ハブと同じ設定（たとえば `--data-dir`）で実行してください。`sudo -u` で実行すると、systemd がサービスにだけ渡す `/etc/ovp-hub/ovp-hub.env` は読み込まれません。そこで `OVP_DATA_DIR` や `OVP_MASTER_KEY` を設定している場合は、それらも渡してください。たとえば先にそのファイルを読み込みます（サービスユーザーは読めます）：`sudo -u ovp-hub sh -c 'set -a; . /etc/ovp-hub/ovp-hub.env; exec /opt/ovp-hub/ovp-hub user reset-password <name>'`。Docker では、コンテナ内で実行します。

```sh
docker exec -it ovp-hub /opt/ovp-hub/ovp-hub user reset-password <name>
```

まだサインインできる場合は、パスワードと現在のコードまたはリカバリーコードを使って、パネルで 2 段階認証を無効にできます。サインインに使ったばかりのコードは再度使えないので、次のコードを待ってください。

## サインインがロックされたのはなぜですか？ {#why-is-my-sign-in-locked}

15 分以内に 5 回サインインに失敗すると、そのユーザー名は 15 分間ロックされます。同じ制限は IP アドレスごとにも適用されます。ユーザー名がロックされている間は、時間が過ぎるまで正しいパスワードでも拒否されます。ただし管理者はロックを解除できます。`ovp-hub user reset-password` と `ovp-hub user disable-totp`（前の質問を参照）は、動作中のハブでもすぐにロックを解除し、**Settings → Users** でユーザーのパスワードをリセットしても解除されます。IP アドレスのロックを解除するコマンドやパネルの操作はなく、15 分間続きます。ユーザー名と IP アドレスのロックはどちらも動作中のハブのメモリにだけ保持されるので、ハブを再起動するとすべて解除されます。ロックが発生すると、有効なすべての通知チャネルにセキュリティ通知が送られます（[アラートと通知](/guide/alerts)を参照）。

## 確認コードが拒否されるのはなぜですか？ {#why-is-my-verification-code-rejected}

2 段階認証のコードはそれぞれ一度しか使えません。2 段階認証の設定を確定するために入力したコードはサインインには使えず、最後に受け付けたコードより古いコードは拒否されます。サインインに使ったばかりのコードは、2 段階認証を無効にするためにも再度使えません。認証アプリに次のコードが表示されるまで（最大 30 秒）待ってから、もう一度試してください。リカバリーコードも一度だけ使えます。

## セットアップコードはどこにありますか？ {#where-do-i-find-the-setup-code}

ハブのマシンにアクセスできる人だけが最初の管理者を作成できるように、セットアップウィザードはワンタイムのコードを求めます。管理者がまだ存在しない間、ハブは起動時にコードをログに出力し（`setup_code=` を含む警告）、データディレクトリの `setup-code` に書き込みます。Docker では `docker logs ovp-hub` または `docker exec ovp-hub cat /data/setup-code`、スクリプトでのインストールでは `journalctl -u ovp-hub` または `sudo cat /var/lib/ovp-hub/setup-code` で確認できます。再起動のたびに新しいコードが作られるので、最新のものを使ってください。ウィザードに「Too many failed attempts…」と表示された場合は、15 分以内にそのアドレスから 5 回の失敗（セットアップコードまたはサインイン）があり、15 分間ロックされています。ロックはアドレスごとです。リバースプロキシの背後では、`trusted_proxies`（`OVP_TRUSTED_PROXIES`）にプロキシのアドレス範囲を設定してください。そうしないと、すべての訪問者がプロキシのアドレスを持ち、全員が 1 つのロックを共有します。ロックはハブのメモリにだけ保持されるので、ハブを再起動すると解除されます。再起動すると新しいコードも作られます。[クイックスタート](/ja/guide/quick-start)をご覧ください。

## 使えないユーザー名はどれですか？ {#which-user-names-cannot-be-used}

`agent`、`system`、`cli` は予約名です。監査ログは、エージェントの登録、ハブ自身、`ovp-hub` コマンドラインを表すためにこれらを使います。セットアップウィザードと **Settings → Users** は、大文字小文字にかかわらず（たとえば `Agent` や `CLI`）これらを拒否します。すでに存在するユーザーには影響しません。

## データはどのくらいの期間保持されますか？ {#how-long-is-data-kept}

既定では、生のサンプルは 24 時間、1 分平均は 7 日間、1 時間平均は 1 年間保持されます。解決済みのアラートは 90 日間、監査ログは 180 日間保持されます。いずれも設定で変更できます。[ハブの設定](/reference/hub-config)をご覧ください。

## バックアップと復元の方法は？ {#how-do-i-back-up-and-restore}

ハブは 24 時間ごと（`OVP_BACKUP_INTERVAL`）にデータベースのスナップショットをバックアップディレクトリ（`OVP_BACKUP_DIR`）に書き込み、最新の 7 つ（`OVP_BACKUP_KEEP`）を保持します。管理者は **Settings → System** で **Back up now** を押してファイルをダウンロードすることも、`ovp-hub backup <file>` を実行することもできます。

復元用のコマンドはありません。バックアップは完全な SQLite データベースファイルなので、復元はファイルのコピーです。

1. ハブを停止します。
2. バックアップファイルをデータディレクトリの `ovp.db` に上書きコピーし、隣に `ovp.db-wal` と `ovp.db-shm` があれば削除します。ファイルの所有者とパーミッションは以前と同じにしてください。
3. `master.key` がデータディレクトリに残っていること（または `OVP_MASTER_KEY` が設定されていること）を確認します。
4. ハブを起動します。`ovp-hub doctor` はデータディレクトリ、キー、データベースを確認します。

バックアップは同じバージョンか、より新しいバージョンのハブにだけ復元してください。ハブは起動時にデータベースをアップグレードしますが、古いハブは新しいハブが書き込んだデータベースを読めません。

`master.key` もバックアップしてください。これは意図的にデータベースのスナップショットに含めていません。これなしでデータベースを復元すると、通知チャネルの秘密情報と OIDC のクライアントシークレットを入力し直し、ユーザーは 2 段階認証を設定し直す必要があります。それまでは、2 段階認証を使っているユーザーはまったくサインインできません。管理者が先に各ユーザーについて `ovp-hub user disable-totp <name>` で 2 段階認証を無効にします。

## ハブのディスクがいっぱいになりそうなときはどうなりますか？ {#what-happens-when-the-hub-s-disk-is-almost-full}

空き容量が `OVP_MIN_FREE_MB`（既定では 200 MB）を下回ると、ハブはメトリクスのサンプルとプローブの結果の書き込みを止めますが、どのデバイスがオンラインかの追跡は続けます。空き容量が制限値を一定の余裕（制限値の 10 分の 1、最低 50 MB）をもって上回ると、再び書き込みます。書き込みを止めている間、スケジュールされたバックアップはスキップされます。`0` に設定するとこの保護は無効になります。

## ハブをルーターで動かせますか？ {#can-the-hub-run-on-my-router}

そのような使い方は想定していません。ルーターのフラッシュとメモリは履歴の保存に向いていません。ハブはサーバー、NAS、ミニ PC、または Docker で動かし、ルーターにはエージェントだけをインストールしてください。

## OmniViewPlus は外部に情報を送信しますか？ {#does-omniviewplus-phone-home}

いいえ。ハブが接続するのは、あなた、またはその更新の確認が指定した場所だけです。

- GitHub。更新の確認が有効な間だけです。毎日の[更新の確認](/guide/update-checks)と、アップグレード時のリリースファイルのダウンロードに使います。これらのリクエストにデバイスやユーザーの情報は含まれず、`OVP_UPDATE_CHECK=false` で無効にできます。
- 設定した通知チャネル。サーバーの欄が空のときに一部のチャネルが使う固定のサービスホストを含みます（[SECURITY.md](https://github.com/tsix2019/omniviewplus/blob/main/SECURITY.md) に一覧があります）。
- ハブ自身が実行するプローブ（`runner` `hub`）の対象。`OVP_HUB_PROBE_ALLOW` の範囲内です。`domain` プローブは `rdap.org` に問い合わせ、`rdap.org` はハブをドメインのレジストリ自身の RDAP サーバーに案内するので、両者はあなたが監視しているドメインを知ることになります。
- [シングルサインオン](/guide/sso)が有効な間は、OpenID Connect プロバイダー。
- [S3 バックアップ](/reference/hub-config#s3-backup)が設定されている間は、S3 互換ストレージ。

エージェントが接続するのは、ハブ、自身のプローブの対象、そして `ovp-agent update` を実行したときの GitHub です。マシンのパブリック IP アドレスの確認は、エージェントに `OVP_PUBLIC_IP_URL` を設定しない限り行いません。

ルーターでは、`router` コレクター（`collectors 'all'` で既定で有効）が、遅延とパケットロスを測るために、すべての WAN インターフェースを通じて 30 秒ごとに `223.5.5.5`（AliDNS）と `1.1.1.1`（Cloudflare）へそれぞれ 3 パケットの ping も送ります。ping にデータは含まれませんが、これらの事業者には WAN のアドレスが見えます。別の宛先は `wan_ping_targets`（LuCI では **WAN probe targets**、それ以外では `OVP_WAN_PING_TARGETS`）で選べます。ping を止めるには、コレクターから `router` を外してください。OpenWrt のパッケージを使うルーターは、インストール時と `opkg update` または `apk update` の実行時に、GitHub Pages（`tsix2019.github.io`）からパッケージフィードもダウンロードします。

## エージェントの報告間隔は変更できますか？ {#can-i-change-how-often-agents-report}

はい。ハブの `OVP_REPORT_INTERVAL` で、すべてのエージェントの基本の間隔（5～300 秒、既定は 30）を設定します。誰かがデバイスページを開いている間、そのデバイスは一時的に 1 秒ごとに報告します。

## OmniView を使っていました。移行できますか？ {#i-used-omniview-can-i-migrate}

OmniViewPlus は別に書き直したもので、OmniView のコードは再利用していません。マシンに新しいエージェントをインストールしてください。OmniView の過去のデータは移行されません。

## 予定されている機能の一覧はどこにありますか？ {#where-is-the-list-of-planned-features}

[ロードマップ](https://github.com/tsix2019/omniviewplus/blob/main/docs/ROADMAP.md)にあります。このドキュメントでは、現在のリリースでできることだけを説明しています。
