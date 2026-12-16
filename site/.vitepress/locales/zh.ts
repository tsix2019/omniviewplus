import type { DefaultTheme, LocaleSpecificConfig } from 'vitepress'
import meta from '../../meta.json'

export const zh: LocaleSpecificConfig<DefaultTheme.Config> = {
  description:
    '轻量的自托管服务器监控：Go 服务端、小巧的 Go 采集端和网页面板。指标、探测、告警与通知，单个二进制即可运行。',
  themeConfig: {
    nav: [
      { text: '指南', link: '/zh/guide/quick-start', activeMatch: '^/zh/guide/' },
      {
        text: '参考',
        activeMatch: '^/zh/(reference|api)/',
        items: [
          { text: '服务端配置', link: '/zh/reference/hub-config' },
          { text: '采集端配置', link: '/zh/reference/agent-config' },
          { text: 'REST 接口', link: '/zh/api/' },
        ],
      },
      { text: '联系', link: '/zh/contact' },
      {
        text: '项目',
        items: [
          { text: '路线图', link: `${meta.repoUrl}/blob/main/docs/ROADMAP.md` },
          { text: '更新日志', link: `${meta.repoUrl}/blob/main/CHANGELOG.md` },
          { text: '参与贡献', link: `${meta.repoUrl}/blob/main/CONTRIBUTING.md` },
        ],
      },
    ],
    sidebar: [
      {
        text: '开始使用',
        items: [
          { text: '快速开始', link: '/zh/guide/quick-start' },
          { text: 'Docker 安装', link: '/zh/guide/install-docker' },
          { text: '脚本安装', link: '/zh/guide/install-script' },
        ],
      },
      {
        text: '安装',
        collapsed: false,
        items: [
          { text: '总览', link: '/zh/guide/install-overview' },
          { text: 'OpenWrt / iStoreOS', link: '/zh/guide/install-openwrt' },
          { text: '群晖', link: '/zh/guide/install-synology' },
          { text: '威联通', link: '/zh/guide/install-qnap' },
          { text: '飞牛 fnOS', link: '/zh/guide/install-fnos' },
          { text: 'unRAID', link: '/zh/guide/install-unraid' },
          { text: 'CasaOS / ZimaOS', link: '/zh/guide/install-casaos' },
          { text: 'TrueNAS SCALE', link: '/zh/guide/install-truenas' },
          { text: 'Proxmox VE', link: '/zh/guide/install-proxmox' },
          { text: 'Kubernetes', link: '/zh/guide/install-kubernetes' },
          { text: '包管理器', link: '/zh/guide/install-packages' },
          { text: 'FreeBSD', link: '/zh/guide/install-freebsd' },
          { text: 'pfSense 与 OPNsense（未验证）', link: '/zh/guide/install-pfsense-opnsense' },
        ],
      },
      {
        text: '使用',
        items: [
          { text: '告警与通知', link: '/zh/guide/alerts' },
          { text: '定期报告', link: '/zh/guide/reports' },
          { text: '需要关注', link: '/zh/guide/attention' },
          { text: '看板', link: '/zh/guide/dashboards' },
          { text: '状态页', link: '/zh/guide/status-pages' },
          { text: '单点登录（OIDC）', link: '/zh/guide/sso' },
          { text: 'Prometheus', link: '/zh/guide/prometheus' },
          { text: '检查更新', link: '/zh/guide/update-checks' },
          { text: 'MCP 服务', link: '/zh/guide/mcp' },
          { text: 'OpenWrt 按设备流量', link: '/zh/guide/router-clients' },
          { text: '常见问题', link: '/zh/guide/faq' },
        ],
      },
      {
        text: '手机 App',
        items: [
          { text: '手机 App', link: '/zh/guide/mobile-app' },
          { text: '隐私政策', link: '/zh/privacy' },
        ],
      },
      {
        text: '参考',
        items: [
          { text: '服务端配置', link: '/zh/reference/hub-config' },
          { text: '采集端配置', link: '/zh/reference/agent-config' },
          { text: 'REST 接口', link: '/zh/api/' },
        ],
      },
      {
        text: '项目',
        items: [{ text: '联系', link: '/zh/contact' }],
      },
    ],
    editLink: {
      pattern: `${meta.repoUrl}/edit/main/site/:path`,
      text: '在 GitHub 上编辑此页',
    },
    docFooter: { prev: '上一页', next: '下一页' },
    outline: { label: '本页目录' },
    lastUpdated: { text: '最后更新于' },
    langMenuLabel: '切换语言',
    returnToTopLabel: '回到顶部',
    sidebarMenuLabel: '菜单',
    darkModeSwitchLabel: '主题',
    lightModeSwitchTitle: '切换到浅色模式',
    darkModeSwitchTitle: '切换到深色模式',
    skipToContentLabel: '跳转到内容',
    notFound: {
      title: '页面不存在',
      quote: '链接可能已失效，或页面已被移动。',
      linkLabel: '返回首页',
      linkText: '返回首页',
    },
  },
}

// Labels of the local search box and dialog for the zh locale.
export const zhSearch: Partial<Omit<DefaultTheme.LocalSearchOptions, 'locales'>> = {
  translations: {
    button: { buttonText: '搜索文档', buttonAriaLabel: '搜索文档' },
    modal: {
      displayDetails: '显示详细列表',
      resetButtonTitle: '清除查询条件',
      backButtonTitle: '关闭搜索',
      noResultsText: '没有找到相关结果',
      footer: {
        selectText: '选择',
        selectKeyAriaLabel: '回车键',
        navigateText: '切换',
        navigateUpKeyAriaLabel: '上方向键',
        navigateDownKeyAriaLabel: '下方向键',
        closeText: '关闭',
        closeKeyAriaLabel: 'Esc 键',
      },
    },
  },
}
