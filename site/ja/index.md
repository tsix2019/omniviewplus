---
layout: home
markdownStyles: false
title: OmniViewPlus
titleTemplate: 軽量なセルフホスト型サーバー監視
ovp:
  hero:
    name: OmniViewPlus
    tagline: 軽量なセルフホスト型サーバー監視
    text: >-
      自分で運用するハブ、各マシンに置く小さなエージェント、リアルタイムに更新される Web パネル。
      1 台から 100 台までのデバイスに対して、メトリクス、ハードウェアとコンテナの状態、プローブ、
      アラート、ダッシュボード、ステータスページを、外部データベースなしで提供します。
    primary:
      text: クイックスタート（英語）
      link: /guide/quick-start
    githubText: GitHub で見る
  install:
    title: 2 つのコマンドで始められます
    steps:
      - label: 1. Docker でハブを起動する
        code: 'docker run -d --name ovp-hub --restart unless-stopped -p 4399:4399 -v ovp-hub-data:/data ghcr.io/tsix2019/omniviewplus-hub:latest'
      - label: 2. ブラウザでポート 4399 を開いて管理者アカウントを作成し、「デバイスを追加」をクリックして、生成されたコマンドを監視したいマシンで実行する
        code: 'curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token>'
    note: パネルがハブのアドレスとワンタイムトークンを自動で入力します。mon.example.com は例です。
  features:
    title: 主な機能
    items:
      - title: 履歴付きのホストメトリクス
        details: CPU（合計とコアごと）、メモリ、スワップ、負荷、稼働時間、マウントポイントごとのディスク使用量、ディスク I/O、ネットワークインターフェースごとのトラフィック。
      - title: ハードウェアとコンテナ
        details: 温度、ファン、GPU、SMART によるディスクの状態、ZFS・btrfs・mdraid のプール、コンテナのメトリクスとライブログ。Docker と SMART へのアクセスは既定でオフで、インストール時に許可します。
      - title: サービスプローブ
        details: HTTP（JSON 条件付き）、TCP、プロセス、ICMP、DNS、TLS 証明書、コンテナ、複数ステップのチェック。ドメインの有効期限やハートビートの確認も行えます。
      - title: ばたつかないアラート
        details: オフライン、メトリクスのしきい値、プローブ失敗のルール。保持時間、復旧用のしきい値、3 段階の重大度、再通知、エスカレーション、サイレンス、定期メンテナンス時間帯に対応します。
      - title: トラフィック台帳
        details: デバイスと課金サイクルごとのトラフィック。上限、期限、プロバイダーの数値への補正、そのアラートに対応します。
      - title: 14 種類の通知チャネル
        details: Feishu、WeCom、DingTalk、Bark、Webhook、メール（SMTP）、Telegram、ntfy、Discord、Slack、Gotify、Server酱、PushPlus、そしてアプリへのプッシュ通知。チャネルの秘密情報は暗号化して保存されます。
      - title: 1 つのバイナリと 1 つの SQLite ファイル
        details: ハブは Web パネルを内蔵した単一の静的バイナリです。MongoDB、InfluxDB、Redis は不要です。
      - title: 日本語は下書きです
        details: このページと日本語版ドキュメントは機械翻訳による下書きで、まだ一部のページしかありません。ない項目は英語のページに移動します。修正は大歓迎です。
  screenshots:
    title: スクリーンショット
    note: ここにあるのは仮の画像です。実際のスクリーンショットはまだありません。
    items:
      - src: /screenshots/overview.svg
        alt: 概要ページのスクリーンショットの仮画像
        caption: 概要
      - src: /screenshots/device.svg
        alt: デバイス詳細ページのスクリーンショットの仮画像
        caption: デバイス詳細
      - src: /screenshots/alerts.svg
        alt: アラートページのスクリーンショットの仮画像
        caption: アラート
  platforms:
    title: 対応プラットフォーム
    note: 各プラットフォームの検証状況は英語のページに記載されています。未検証のものは「Not verified」と表示されます。
    overview:
      text: すべてのインストール方法と検証状況
      link: /guide/install-overview
    items:
      - title: Linux のエージェント
        details: amd64、arm64、armv7、386、riscv64、mipsle、mips。systemd、OpenRC、procd のサービスとして動作します。
      - title: Windows と macOS のエージェント
        details: Windows（amd64、arm64）は Windows サービス、macOS（amd64、arm64）は launchd デーモンとして動作します。
      - title: ハブ
        details: Linux（amd64、arm64、armv7）、Windows（amd64）、macOS（amd64、arm64）。
      - title: ルーターと NAS
        details: OpenWrt、Synology、QNAP、fnOS、unRAID、CasaOS、TrueNAS SCALE。いずれもハードウェアでは未検証です。
  scope:
    title: 意図的に行わないこと
    items:
      - リモートターミナル、ファイルマネージャー、リモートコマンド実行はありません。エージェントはハブからのコマンドを実行しません。
      - アプリランチャーやサードパーティ製アプリのウィジェットはありません。OmniViewPlus は監視ツールです。
      - ハブをルーターで動かすことは想定していません。ルーターで動かすのはエージェントのみです。
      - 外部データベースには依存しません。
    roadmapText: 今後の予定はロードマップをご覧ください
---

<OvpHome />
