import { existsSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import type { DefaultTheme, LocaleSpecificConfig } from 'vitepress'
import { en } from './en'

const siteDir = fileURLToPath(new URL('../../', import.meta.url))

// Japanese labels of the English navigation; labels not listed stay English.
const LABELS: Record<string, string> = {
  Guide: 'ガイド',
  Reference: 'リファレンス',
  'Hub configuration': 'ハブの設定',
  'Agent configuration': 'エージェントの設定',
  'REST API': 'REST API',
  Contact: '連絡先',
  Project: 'プロジェクト',
  Roadmap: 'ロードマップ',
  Changelog: '変更履歴',
  Contributing: '貢献ガイド',
  'Getting started': 'はじめに',
  'Quick start': 'クイックスタート',
  'Install with Docker': 'Docker でインストール',
  'Install with the script': 'スクリプトでインストール',
  Installation: 'インストール',
  Overview: '概要',
  'Package managers': 'パッケージマネージャー',
  'Using OmniViewPlus': '使い方',
  'Alerts and notifications': 'アラートと通知',
  'Periodic reports': '定期レポート',
  'Needs attention': '要確認',
  Dashboards: 'ダッシュボード',
  'Status pages': 'ステータスページ',
  'Single sign-on (OIDC)': 'シングルサインオン（OIDC）',
  'Update checks': '更新の確認',
  'MCP server': 'MCP サーバー',
  'Per-client traffic on OpenWrt': 'OpenWrt のクライアント別トラフィック',
  FAQ: 'よくある質問',
  'Mobile app': 'モバイルアプリ',
  'Privacy policy': 'プライバシーポリシー',
}

// A link goes to the Japanese page when it exists, otherwise to English. The
// stub at /ja/<page> of an untranslated page (site/ja/[page].md) only links
// to English, so the sidebar skips it.
function jaLink(link: string): string {
  if (!link.startsWith('/')) return link
  const page = link === '/' ? 'index' : link.slice(1).replace(/\/$/, '/index')
  return existsSync(`${siteDir}ja/${page}.md`) ? `/ja${link}` : link
}

function convert<T>(value: T): T {
  if (Array.isArray(value)) return value.map(convert) as T
  if (value !== null && typeof value === 'object') {
    const out: Record<string, unknown> = {}
    for (const [k, v] of Object.entries(value)) {
      if (k === 'text' && typeof v === 'string') out[k] = LABELS[v] ?? v
      else if (k === 'link' && typeof v === 'string') out[k] = jaLink(v)
      else if (k === 'activeMatch' && typeof v === 'string') out[k] = v.replace(/^\^\//, '^/(ja/)?')
      else out[k] = convert(v)
    }
    return out as T
  }
  return value
}

export const ja: LocaleSpecificConfig<DefaultTheme.Config> = {
  description:
    '軽量なセルフホスト型サーバー監視：Go のハブ、小さな Go エージェント、Web パネル。メトリクス、プローブ、アラート、通知を単一のバイナリで。日本語版は機械翻訳の下書きです。',
  themeConfig: {
    ...convert(en.themeConfig),
    editLink: { pattern: en.themeConfig?.editLink?.pattern ?? '', text: 'GitHub でこのページを編集' },
    docFooter: { prev: '前のページ', next: '次のページ' },
    outline: { label: 'このページの内容' },
    lastUpdated: { text: '最終更新' },
    langMenuLabel: '言語を切り替え',
    returnToTopLabel: 'トップへ戻る',
    sidebarMenuLabel: 'メニュー',
    darkModeSwitchLabel: 'テーマ',
    lightModeSwitchTitle: 'ライトモードに切り替え',
    darkModeSwitchTitle: 'ダークモードに切り替え',
    skipToContentLabel: '本文へ移動',
    notFound: {
      title: 'ページが見つかりません',
      quote: 'リンクが古いか、ページが移動した可能性があります。',
      linkLabel: 'ホームへ戻る',
      linkText: 'ホームへ戻る',
    },
  },
}

export const jaSearch: Partial<Omit<DefaultTheme.LocalSearchOptions, 'locales'>> = {
  translations: {
    button: { buttonText: 'ドキュメントを検索', buttonAriaLabel: 'ドキュメントを検索' },
    modal: {
      displayDetails: '詳細を表示',
      resetButtonTitle: '検索をクリア',
      backButtonTitle: '検索を閉じる',
      noResultsText: '一致する結果がありません',
      footer: {
        selectText: '選択',
        selectKeyAriaLabel: 'Enter キー',
        navigateText: '移動',
        navigateUpKeyAriaLabel: '上矢印キー',
        navigateDownKeyAriaLabel: '下矢印キー',
        closeText: '閉じる',
        closeKeyAriaLabel: 'Esc キー',
      },
    },
  },
}
