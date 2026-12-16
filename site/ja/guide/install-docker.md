# Docker でインストール {#install-with-docker}

::: info 機械翻訳
このページは英語版をもとに機械翻訳した下書きで、まだネイティブスピーカーの校正を受けていません。誤りを見つけたら GitHub で修正を提案してください（[翻訳ガイド](https://github.com/tsix2019/omniviewplus/blob/main/CONTRIBUTING.md#translations)）。
:::

GitHub Container Registry で 2 つのイメージを公開しています。

| イメージ | プラットフォーム |
|---|---|
| `ghcr.io/tsix2019/omniviewplus-hub` | `linux/amd64`、`linux/arm64`、`linux/arm/v7` |
| `ghcr.io/tsix2019/omniviewplus-agent` | `linux/amd64`、`linux/arm64`、`linux/arm/v7`、`linux/386`、`linux/riscv64` |

## ハブ {#hub}

### Docker Compose {#docker-compose}

```yaml
services:
  ovp-hub:
    image: ghcr.io/tsix2019/omniviewplus-hub:latest
    container_name: ovp-hub
    restart: unless-stopped
    ports:
      - "4399:4399"
    volumes:
      - ovp-hub-data:/data
    environment:
      # The address users and agents use to reach the hub. Needed behind a
      # reverse proxy; remove the line if you reach the hub directly.
      OVP_PUBLIC_URL: "https://mon.example.com"

volumes:
  ovp-hub-data:
```

```sh
docker compose up -d
```

次に、ブラウザでポート `4399` を開き、[クイックスタート](/ja/guide/quick-start)の手順 2 から進めます。セットアップウィザードはワンタイムのセットアップコードを求めます。`docker logs ovp-hub`（`setup_code=` を含む警告）または `docker exec ovp-hub cat /data/setup-code` で確認してください。リポジトリにはこのファイルが [`deploy/docker-compose.yml`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/docker-compose.yml) としても含まれていて、コメントを外すだけで使えるエージェントのサービスも入っています。

### イメージの動作 {#what-the-image-does}

- ハブは特権を持たないユーザー `10001` として動作します。
- すべての状態は `/data` の下にあります。データベース、マスターキーファイル `master.key`、`/data/backups` 内のバックアップ、そして作成した場合は `config.yaml` です。最初の管理者が作成されるまでは、セットアップウィザードが求めるワンタイムコードの `setup-code` も置かれます。
- コンテナには `/healthz` を呼び出すヘルスチェックがあります。
- イメージには対応するすべてのアーキテクチャのエージェントバイナリが含まれているため、インストールスクリプトは GitHub ではなく自分のハブからエージェントをダウンロードできます。

名前付きボリュームの代わりにホストのディレクトリをバインドマウントする場合は、ユーザー `10001` が書き込めるようにしてください。

```sh
sudo mkdir -p /srv/ovp-hub
sudo chown -R 10001:10001 /srv/ovp-hub
```

### 設定 {#settings}

ハブのすべての設定は環境変数で指定できます。全一覧は[ハブの設定](/reference/hub-config)にあります。Docker でよく使うものは次のとおりです。

| 変数 | 用途 |
|---|---|
| `OVP_PUBLIC_URL` | ハブの外部アドレス。インストールコマンドと通知のリンクに使われます |
| `OVP_TRUSTED_PROXIES` | リバースプロキシの CIDR 範囲。ハブがその `X-Forwarded-*` ヘッダーを信頼するようになります |
| `OVP_MASTER_KEY` | マスターキーを `/data/master.key` に置く代わりに自分で渡します |
| `OVP_UPDATE_CHECK` | `false` にすると毎日の更新の確認を無効にします |

### リバースプロキシの背後で使う {#behind-a-reverse-proxy}

ハブを nginx、Caddy、Traefik などの背後に置く場合は、ハブに次の両方を設定します。

- `OVP_PUBLIC_URL`。例：`https://mon.example.com`。これがないと、インストールコマンドは各リクエストの `Host` ヘッダーから組み立てられ（ハブは `X-Forwarded-Host` を使いません）、プロキシが `Host` を書き換えると誤ったものになります。また、通知にリンクが含まれません。
- `OVP_TRUSTED_PROXIES`。プロキシのアドレス範囲です。ハブはこのアドレスからのものに限り `X-Forwarded-Proto` と `X-Forwarded-For` を尊重します。これがないと、ハブはすべてのクライアントをプロキシとして扱います。

プロキシでは、さらに 2 つのパスを特別に扱う必要があります。

- `/ws/agent` は長時間維持される WebSocket 接続なので、プロキシは `Upgrade` と `Connection` ヘッダーを転送する必要があります。
- `/api/v1/stream`（パネルのライブ更新、Server-Sent Events）はバッファリングしてはいけません。

nginx の完全な例は [`deploy/nginx.conf.example`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/nginx.conf.example) にあります。

### 更新 {#updating}

Docker で動くハブは自分のバイナリを置き換えません。**About** ページに新しいバージョンが表示されたら、新しいイメージを取得してコンテナを作り直します。

```sh
docker compose pull
docker compose up -d
```

### バックアップ {#backups}

ハブは 24 時間ごとにデータベースの一貫したスナップショットを `/data/backups` に書き込み、最新の 7 つを保持します。マスターキーはこのスナップショットに**含まれません**。`/data/master.key` のコピーをバックアップと一緒に保管してください。マスターキーがないと、復元したデータベースは動作しますが、通知チャネルの秘密情報と 2 段階認証を設定し直す必要があります。それまでは、2 段階認証を使っているユーザーはまったくサインインできません。先に各ユーザーについて `docker exec -it ovp-hub /opt/ovp-hub/ovp-hub user disable-totp <name>` で 2 段階認証を無効にしてください。

## エージェント {#agent}

エージェントはホストのメトリクスを直接読むため、インストールスクリプトを使う方法をおすすめします。ホストにバイナリをインストールできない、またはしたくない場合にコンテナを使ってください。

```sh
docker run -d --name ovp-agent --restart unless-stopped \
  --network host --pid host \
  -v /proc:/host/proc:ro \
  -v /sys:/host/sys:ro \
  -v /:/host/root:ro,rslave \
  -v ovp-agent-state:/var/lib/ovp-agent \
  -e HOST_PROC=/host/proc -e HOST_SYS=/host/sys -e HOST_ETC=/host/root/etc \
  -e HOST_ROOT=/host/root \
  -e OVP_HUB=https://mon.example.com \
  -e OVP_ENROLL_TOKEN=<enrollment token> \
  ghcr.io/tsix2019/omniviewplus-agent:latest
```

各オプションの理由は次のとおりです。

| オプション | 理由 |
|---|---|
| `--network host` | ネットワークのメトリクスがホストのインターフェースを表すようにし、プローブがホスト上のサービスに到達できるようにします |
| `--pid host` | プロセスのプローブがホストのプロセスを見られるようにします |
| `/proc`、`/sys`（読み取り専用）、`HOST_PROC`、`HOST_SYS` | ホストの CPU、メモリ、ディスク I/O、ネットワークのカウンター。2 つの変数でマウント先をエージェントに伝えます |
| `/`（読み取り専用、`rslave`）、`HOST_ROOT` | ホストのファイルシステムのディスク使用量。`HOST_ROOT` でホストのルートのマウント先を伝えるので、エージェントはコンテナではなくホストのファイルシステムを読みます。`rslave` により、コンテナの起動後にホストがマウントしたファイルシステムも見えるようになります |
| `ovp-agent-state` ボリューム | ハブが発行したデバイストークンを保持し、作り直したコンテナが同じデバイスになるようにします |

`/` の下にマウントされたファイルシステムまで読み取り専用になるのは、読み取り専用のバインドマウントが再帰的に適用される Docker Engine 25.0 以降かつ Linux 5.12 以降の場合だけです。それより古いカーネルやエンジンでは、それらのファイルシステム（データディスクなど）はコンテナ内で読み書き可能としてマウントされ、パーミッションがユーザー `10001` に許す範囲で書き込めてしまいます。コンテナの起動後にホストがマウントしたファイルシステムは、`rslave` を通じてそれ自身のマウントオプションのまま届きます。エージェントがそこに書き込むことはありません。リスクはエージェントが乗っ取られた場合です。カーネルとエンジンのバージョンは `uname -r` と `docker version` で確認できます。

登録トークンの代わりに、`OVP_TOKEN` でデバイストークンを渡すこともできます。ホストで `docker inspect` を実行できる人はコンテナの環境変数を読めるので、トークンはシェルの履歴ではなく `.env` ファイルや Compose のシークレットに保管してください。すべての設定は[エージェントの設定](/reference/agent-config)に一覧があります。`deploy/docker-compose.yml` には、同じエージェントのサービスがコメントアウトされたブロックとして入っています。

Docker で動くエージェントは自動でアップグレードしません。新しいイメージを取得してコンテナを作り直してください。

### コンテナと Docker ソケット {#containers-and-the-docker-socket}

追加のオプションがないと、コンテナ内のエージェントはホストのコンテナを見られないため、`containers` のメトリクスは非対応として報告され、コンテナのログも提供されません。このホストのコンテナを監視するには、エージェントに Docker ソケットとソケットのグループを与えます。エージェントはユーザー `10001` として動作するので、マウントだけでなくグループも必要です。

```sh
docker run ... \
  -v /var/run/docker.sock:/var/run/docker.sock:ro \
  --group-add "$(stat -c %g /var/run/docker.sock)" \
  ...
```

`deploy/docker-compose.yml` のエージェントのサービスには、同じ 2 つの設定がコメントアウトされた行として入っています（`- /var/run/docker.sock:/var/run/docker.sock:ro` と `group_add`）。

::: warning これによりエージェントのコンテナはホストの root と同等になります
Docker ソケットを使える人は、ホストの `/` をマウントした特権コンテナを起動できます。そのため、エージェントのコンテナと、それを乗っ取った人はホストを支配できます。`:ro` はソケットファイルを読み取り専用にするだけで、Docker API を通じてできることは制限しません。エージェント自体は `GET` リクエストしか送りません。このホストでそれが許容できる場合にだけソケットをマウントしてください。
:::

### v0.2 のコレクターがコンテナ内で見られるもの {#what-the-v0-2-collectors-can-see-in-the-container}

| コレクター | エージェントのコンテナ内 |
|---|---|
| `sensors` | 動作します。ホストの `/sys`（`HOST_SYS`）から読みます |
| `gpu` | AMD はホストの `/sys` から読みます。Nvidia と Intel には `nvidia-smi` と `intel_gpu_top` が必要ですが、イメージには含まれていません |
| `smart` | 非対応：イメージに `smartctl` が含まれていません |
| `pools` | Linux の md アレイはホストの `/proc/mdstat` から読みます。ZFS と btrfs には `zpool` と `btrfs` が必要ですが、イメージには含まれていません |
| `containers` | Docker ソケットがある場合のみ。上記を参照してください |
| `services` | 非対応：コンテナ内のエージェントはホストの systemd ユニットとパッケージを見られないため、`svc.failed` と `pkg.updates` は非対応として報告されます |

SMART のデータ、ZFS や btrfs のプール、サービスが必要な場合は、代わりに[インストールスクリプト](/ja/guide/install-script)でホストにエージェントをインストールしてください。
