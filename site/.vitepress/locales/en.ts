import type { DefaultTheme, LocaleSpecificConfig } from 'vitepress'
import meta from '../../meta.json'

export const en: LocaleSpecificConfig<DefaultTheme.Config> = {
  description:
    'Lightweight self-hosted server monitoring: a Go hub, a tiny Go agent and a web panel. Metrics, probes, alerts and notifications in a single binary.',
  themeConfig: {
    nav: [
      { text: 'Guide', link: '/guide/quick-start', activeMatch: '^/guide/' },
      {
        text: 'Reference',
        activeMatch: '^/(reference|api)/',
        items: [
          { text: 'Hub configuration', link: '/reference/hub-config' },
          { text: 'Agent configuration', link: '/reference/agent-config' },
          { text: 'REST API', link: '/api/' },
        ],
      },
      { text: 'Contact', link: '/contact' },
      {
        text: 'Project',
        items: [
          { text: 'Roadmap', link: `${meta.repoUrl}/blob/main/docs/ROADMAP.md` },
          { text: 'Changelog', link: `${meta.repoUrl}/blob/main/CHANGELOG.md` },
          { text: 'Contributing', link: `${meta.repoUrl}/blob/main/CONTRIBUTING.md` },
        ],
      },
    ],
    sidebar: [
      {
        text: 'Getting started',
        items: [
          { text: 'Quick start', link: '/guide/quick-start' },
          { text: 'Install with Docker', link: '/guide/install-docker' },
          { text: 'Install with the script', link: '/guide/install-script' },
        ],
      },
      {
        text: 'Installation',
        collapsed: false,
        items: [
          { text: 'Overview', link: '/guide/install-overview' },
          { text: 'OpenWrt / iStoreOS', link: '/guide/install-openwrt' },
          { text: 'Synology', link: '/guide/install-synology' },
          { text: 'QNAP', link: '/guide/install-qnap' },
          { text: 'fnOS', link: '/guide/install-fnos' },
          { text: 'unRAID', link: '/guide/install-unraid' },
          { text: 'CasaOS / ZimaOS', link: '/guide/install-casaos' },
          { text: 'TrueNAS SCALE', link: '/guide/install-truenas' },
          { text: 'Proxmox VE', link: '/guide/install-proxmox' },
          { text: 'Kubernetes', link: '/guide/install-kubernetes' },
          { text: 'Package managers', link: '/guide/install-packages' },
          { text: 'FreeBSD', link: '/guide/install-freebsd' },
          { text: 'pfSense and OPNsense (not verified)', link: '/guide/install-pfsense-opnsense' },
        ],
      },
      {
        text: 'Using OmniViewPlus',
        items: [
          { text: 'Alerts and notifications', link: '/guide/alerts' },
          { text: 'Periodic reports', link: '/guide/reports' },
          { text: 'Needs attention', link: '/guide/attention' },
          { text: 'Dashboards', link: '/guide/dashboards' },
          { text: 'Status pages', link: '/guide/status-pages' },
          { text: 'Single sign-on (OIDC)', link: '/guide/sso' },
          { text: 'Prometheus', link: '/guide/prometheus' },
          { text: 'Update checks', link: '/guide/update-checks' },
          { text: 'MCP server', link: '/guide/mcp' },
          { text: 'Per-client traffic on OpenWrt', link: '/guide/router-clients' },
          { text: 'FAQ', link: '/guide/faq' },
        ],
      },
      {
        text: 'Mobile app',
        items: [
          { text: 'Mobile app', link: '/guide/mobile-app' },
          { text: 'Privacy policy', link: '/privacy' },
        ],
      },
      {
        text: 'Reference',
        items: [
          { text: 'Hub configuration', link: '/reference/hub-config' },
          { text: 'Agent configuration', link: '/reference/agent-config' },
          { text: 'REST API', link: '/api/' },
        ],
      },
      {
        text: 'Project',
        items: [{ text: 'Contact', link: '/contact' }],
      },
    ],
    editLink: {
      pattern: `${meta.repoUrl}/edit/main/site/:path`,
      text: 'Edit this page on GitHub',
    },
  },
}
