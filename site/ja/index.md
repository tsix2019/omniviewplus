---
layout: home
markdownStyles: false
title: OmniViewPlus
titleTemplate: 軽量なセルフホスト型サーバー監視
description: 軽量なセルフホスト型サーバー監視（日本語版は機械翻訳の下書きです）。Go のハブ、小さな Go エージェント、Web パネル。
ovp:
  hero:
    name: OmniViewPlus
    tagline: 軽量なセルフホスト型サーバー監視
    text: 自分で運用するハブ、各マシンに置く小さなエージェント、リアルタイムに更新される Web パネル。1 台から 100 台までのデバイスに対して、メトリクス、ハードウェアとコンテナの状態、プローブ、アラート、ダッシュボード、ステータスページを、外部データベースなしで提供します。
    notice:
      text: 日本語版は英語版をもとに機械翻訳した下書きで、まだネイティブスピーカーの校正を受けていません。翻訳済みのページはまだ一部だけで、未翻訳のページは英語版へ案内します。改善の提案を歓迎します。
      linkText: 翻訳ガイド
      link: https://github.com/tsix2019/omniviewplus/blob/main/CONTRIBUTING.md#translations
    primary:
      text: クイックスタート
      link: /ja/guide/quick-start
    githubText: GitHub で見る
  install:
    title: 2 つのコマンドで始められます
    steps:
      - label: 1. Docker でハブを起動する
        code: 'docker run -d --name ovp-hub --restart unless-stopped -p 4399:4399 -v ovp-hub-data:/data ghcr.io/tsix2019/omniviewplus-hub:latest'
      - label: 2. ブラウザでポート 4399 を開いて管理者アカウントを作成し、「Add device」をクリックして、生成されたコマンドを監視したいマシンで実行する
        code: 'curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token>'
    note: パネルがハブのアドレスとワンタイムトークンを自動で入力します。mon.example.com は例です。
  features:
    title: 主な機能
    items:
      - title: 履歴付きのホストメトリクス
        details: CPU（合計とコアごと）、メモリ、スワップ、負荷、稼働時間、マウントポイントごとのディスク使用量、ディスク I/O、ネットワークインターフェースごとのトラフィック。既定では、生のサンプルを 24 時間、1 分平均を 7 日間、1 時間平均を 1 年間保持します。
      - title: ハードウェアとコンテナ
        details: 温度、ファン、GPU、SMART によるディスクの状態、ZFS・btrfs・mdraid のプール。コンテナごとのメトリクスとライブログ表示、失敗した systemd ユニット、保留中のパッケージ更新。Docker と SMART データへのアクセスは既定でオフで、インストール時に許可します。SMART、GPU、コンテナのログはまだ実際のハードウェアで確認していません。
      - title: サービスプローブ
        details: JSON の条件付き HTTP、TCP、プロセス、ICMP、DNS、TLS 証明書、コンテナ、複数ステップのチェックを、エージェントが監視対象のサービスのそばで実行します。ドメインの有効期限やハートビートの確認を含め、ハブ自身が実行するプローブもあります。各エージェントとハブの許可リストで、プローブできる対象を決めます。
      - title: ばたつかないアラート
        details: オフライン、メトリクスのしきい値、プローブ失敗のルール。保持時間と別の復旧しきい値に対応します。異常検知のルール、3 段階の重大度、再通知、未確認のアラートのエスカレーション、サイレンス、定期的なメンテナンス時間帯に対応します。コンテナの異常終了、頻繁な再起動、ヘルスチェック失敗の既定ルールと、チャンネルごとに critical 未満のアラートをまとめるダイジェストもあります。どちらも実際のコンテナや通知サービスではまだ確認していません。
      - title: トラフィック台帳
        details: デバイスと課金サイクルごとのトラフィック。上限、有効期限、プロバイダーの数値への補正に対応し、どちらにもアラートを設定できます。
      - title: 14 種類の通知チャネル
        details: Feishu、WeCom、DingTalk、Bark、汎用 Webhook、メール（SMTP）、Telegram、ntfy、Discord、Slack、Gotify、Server酱（ServerChan）、PushPlus、そしてプッシュリレーを通じた OmniViewPlus アプリへのプッシュ通知。チャネルの秘密情報は暗号化してから保存します。Discord、Slack、Gotify、Server酱、PushPlus はまだ実際のサービスで確認しておらず、アプリへのプッシュ通知は実際のスマートフォンに届いたことがありません。
      - title: 要注意、ダッシュボード、ステータスページ
        details: いっぱいになりそうなディスク、期限が近い証明書、オフラインのエージェントなど、近いうちに確認すべきものを 1 つの一覧にまとめます。自分で配置するダッシュボード。稼働率、障害の記録、バッジ、オプションの独自ドメインを備え、選んだ名前だけを表示する公開ステータスページ。
      - title: マシンごとに 1 つのコマンド
        details: パネルがインストールコマンドを生成します。1 つの登録トークンで多数のマシンを登録でき、各マシンはその後それぞれ専用のデバイストークンを受け取ります。
      - title: 見ているときはリアルタイム
        details: パネルは Server-Sent Events で更新を受け取ります。デバイスページを開いている間、そのエージェントは 1 秒ごとに報告し、閉じると通常の 30 秒間隔に戻ります。
      - title: ユーザーとアクセス制御
        details: 3 つのロール（管理者、オペレーター、閲覧者）を持つ複数のユーザー、TOTP による 2 段階認証、OpenID Connect によるシングルサインオン、API トークン、監査ログ。
      - title: 1 つのバイナリと 1 つの SQLite ファイル
        details: ハブは Web パネルを内蔵した単一の静的バイナリです。MongoDB、InfluxDB、Redis は不要です。スケジュールされたローカルバックアップを内蔵し、S3 互換ストレージにアップロードすることもできます。Prometheus はハブと、オプションで各エージェントからメトリクスを収集できます。
      - title: モバイルアプリ
        details: v0.6.0 から、サーバー、デバイス、アラート、プローブ、ホーム画面のウィジェットを備えた Android と iPhone のアプリがあり、QR コードでペアリングします。プッシュ通知には自分で運用するリレーが必要で、提供はしていません。アプリはまだ実機で動かしていません。
      - title: ログ、レポート、AI アシスタント
        details: v0.7.0 から、Linux マシンの systemd ジャーナルをリアルタイムに表示し、週次または月次のレポートをメールとチャットのチャネルに送り、読み取り専用の MCP サーバーを通じて Claude Code などの AI アシスタントにデータを読ませ、OpenWrt ルーターでデバイスごとのトラフィックを確認できます。どれも有効にするまで動作せず、一部はまだ検証されていません。
      - title: 検証付きの更新
        details: ハブは 1 日 1 回 GitHub Releases を確認し、新しいバージョンがあれば知らせます。`ovp-hub update`、`ovp-agent update`、配信されたアップグレードを受け取るエージェントは、チェックサムファイルの署名を検証します。確認は無効にできます。
      - title: 英語、中国語、日本語
        details: パネルとこのドキュメントは英語と簡体字中国語で管理しています。繁体字中国語は簡体字から自動変換し、日本語は機械翻訳の下書きです。ライトテーマとダークテーマ、スマートフォンでも使え、PWA としてインストールできます。
  screenshots:
    title: スクリーンショット
    note: 2026-12-18 にデモ環境で撮影しました（Web パネル、ダークテーマ）。web-01 は Docker コンテナを監視する実際のエージェントで、ほかの 5 台はシミュレーション（ovp-sim）です。画面は英語表示です。
    items:
      - src: /screenshots/overview.png
        alt: 3 つのグループに分かれた 6 台のデバイスと、それぞれの CPU・メモリ・ディスク使用率を表示した概要ページ
        caption: 概要
      - src: /screenshots/device.png
        alt: CPU・メモリ・負荷・ネットワークの履歴グラフを表示した db-01 のデバイス詳細ページ
        caption: デバイス詳細
      - src: /screenshots/alerts.png
        alt: 発生中のコンテナアラートを表示したアラートページ
        caption: アラート
  platforms:
    title: 対応プラットフォーム
    note: systemd と Docker は CI とテストで動作を確認しています。Windows サービス、launchd、procd、OpenRC の経路は、このリリースではまだ実際のシステムでテストしておらず、v0.5.0 で追加されたパッケージ（OpenWrt、NAS、Proxmox VE、Kubernetes、パッケージマネージャー）もすべて同様です。それらのページには「Not verified」と表示されます。v0.7.0 で追加された FreeBSD のエージェントも、まだ FreeBSD、pfSense、OPNsense で動かしていません。報告を歓迎します（README の「Tested platforms」を参照）。
    overview:
      text: すべてのインストール方法と検証状況
      link: /guide/install-overview
    items:
      - title: Linux のエージェント
        details: amd64、arm64、armv7、386、riscv64、mipsle、mips。systemd、OpenRC、procd のサービスとして動作します。
      - title: Windows と macOS のエージェント
        details: Windows（amd64、arm64）は Windows サービスとして、macOS（amd64、arm64）は launchd デーモンとして動作します。
      - title: ハブ
        details: Linux（amd64、arm64、armv7）、Windows（amd64）、macOS（amd64、arm64）。
      - title: Docker イメージ
        details: ハブのイメージは linux/amd64、linux/arm64、linux/arm/v7 向けです。エージェントのイメージは linux/386 と linux/riscv64 にも対応します。
      - title: ルーター
        details: OpenWrt、ImmortalWrt、iStoreOS（v0.5.0 から）。署名付きフィードから、エージェントと LuCI アプリのパッケージを提供します。24.10 では opkg、25.12 では apk を使います。
      - title: NAS
        details: Synology DSM 7、QNAP、fnOS、unRAID、CasaOS / ZimaOS、TrueNAS SCALE（v0.5.0 から）。ハブとエージェントのコンテナ、Synology と QNAP 向けのエージェントのパッケージ。
      - title: Proxmox VE と Kubernetes
        details: 先にリリースを検証するスクリプトで作成する、Proxmox VE の LXC コンテナ内のハブ。ハブを StatefulSet、エージェントを DaemonSet として動かす Helm チャート（v0.5.0 から）。
      - title: パッケージマネージャー
        details: Homebrew（macOS と Linux、コマンドラインツールのみ）、Scoop と WinGet（Windows）でのエージェント。v0.5.0 から。
      - title: FreeBSD
        details: FreeBSD amd64 のエージェントを rc.d サービスとして実行します。pfSense と OPNsense では起動時に開始する設定が別に必要です（v0.7.0 から、未検証）。
  scope:
    title: 意図的に行わないこと
    items:
      - リモートターミナル、ファイルマネージャー、リモートコマンド実行はありません。エージェントはハブからのコマンドを決して実行しません。
      - アプリランチャーやサードパーティ製アプリのウィジェットはありません。OmniViewPlus は監視ツールです。
      - ハブをルーターで動かすことは想定していません。ルーターで動かすのはエージェントだけです。
      - 外部データベースには依存しません。
    roadmapText: 今後の予定はロードマップをご覧ください
---

<OvpHome />
