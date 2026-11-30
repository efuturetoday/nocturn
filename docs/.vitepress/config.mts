import { defineConfig, type DefaultTheme } from 'vitepress'

// nocturn's documentation site. Served by GitHub Pages at https://efuturetoday.github.io/nocturn/,
// so every URL starts with /nocturn/. Everything in docs/public/ is copied into the site root as it
// is: catalog.json (the Library every daemon loads), qr/, android/ and the screenshots.
// The pages are organised by product area; the page type (overview, tutorial, how-to, reference,
// explanation, troubleshooting) is a frontmatter tag, never a section. See docs/CONVENTIONS.md.

const repo = 'https://github.com/efuturetoday/nocturn'

/** An area's page group: the overview first, then its pages, collapsed until opened. */
function area(text: string, base: string, items: [string, string][]): DefaultTheme.SidebarItem {
  return {
    text,
    link: `${base}/`,
    collapsed: true,
    items: items.map(([label, page]) => ({ text: label, link: `${base}/${page}` })),
  }
}

const sidebar: DefaultTheme.Sidebar = [
  {
    text: 'Start',
    items: [
      { text: 'Getting started', link: '/start/getting-started' },
      {
        text: 'Fundamentals',
        link: '/start/fundamentals/',
        items: [
          { text: 'How a request runs', link: '/start/fundamentals/how-a-request-runs' },
          { text: 'The permission tree', link: '/start/fundamentals/permission-tree' },
          { text: 'Where secrets live', link: '/start/fundamentals/where-secrets-live' },
        ],
      },
      { text: 'Homelab checklist', link: '/start/homelab-checklist' },
    ],
  },
  {
    text: 'Talk',
    items: [
      { text: 'Chat', link: '/talk/chat' },
      { text: 'Voice', link: '/talk/voice' },
    ],
  },
  {
    text: 'Know',
    items: [
      { text: 'Persona', link: '/know/persona' },
      { text: 'Memory', link: '/know/memory' },
      { text: 'Knowledge', link: '/know/knowledge' },
      { text: 'Files', link: '/know/files' },
    ],
  },
  {
    text: 'Work',
    items: [
      { text: 'Work items', link: '/work/work-items' },
      { text: 'Mail', link: '/work/mail' },
      { text: 'Automations', link: '/work/automations' },
      { text: 'Widgets', link: '/work/widgets' },
    ],
  },
  {
    text: 'Control',
    items: [
      area('Approvals', '/control/approvals', [
        ['Answer an approval', 'answer-an-approval'],
        ['Choose how long a yes counts', 'how-long-a-yes-counts'],
        ['Review a draft', 'review-a-draft'],
        ['Approval reference', 'reference'],
        ['Troubleshooting', 'troubleshooting'],
      ]),
      area('Permissions', '/control/permissions', [
        ['Your first approval', 'first-approval'],
        ['Allow a tool for an agent', 'allow-a-tool-for-an-agent'],
        ['Make a tool always ask', 'make-a-tool-always-ask'],
        ['Review what you allowed', 'review-what-you-allowed'],
        ['Permission reference', 'reference'],
        ['Built-in tools', 'tools'],
        ['Troubleshooting', 'troubleshooting'],
      ]),
      area('Secrets', '/control/secrets', [
        ['Give a server its token', 'give-a-server-its-token'],
        ['Connect Vaultwarden', 'connect-vaultwarden'],
        ['Manage secrets from the terminal', 'manage-secrets'],
        ['Secrets reference', 'reference'],
        ['Troubleshooting', 'troubleshooting'],
      ]),
      area('SSH', '/control/ssh', [
        ['Run your first command', 'first-command'],
        ['Allow commands on a host', 'allow-commands'],
        ['Host keys', 'host-keys'],
        ['SSH reference', 'reference'],
        ['Troubleshooting', 'troubleshooting'],
      ]),
    ],
  },
  {
    text: 'Extend',
    items: [
      { text: 'Library', link: '/extend/library' },
      { text: 'Skills', link: '/extend/skills' },
      { text: 'Plugins', link: '/extend/plugins' },
      { text: 'MCP servers', link: '/extend/mcp-servers' },
      { text: 'Widget templates', link: '/extend/widget-templates' },
    ],
  },
  {
    text: 'Run',
    items: [
      { text: 'Docker', link: '/run/docker' },
      { text: 'Workspaces', link: '/run/workspaces' },
      { text: 'Remote access', link: '/run/remote-access' },
      { text: 'Updates', link: '/run/updates' },
      { text: 'Configuration', link: '/run/configuration' },
      { text: 'CLI', link: '/run/cli' },
    ],
  },
]

export default defineConfig({
  title: 'nocturn',
  description: 'Your secure personal AI assistant.',
  lang: 'en',
  base: '/nocturn/',
  cleanUrls: true,
  // The files about the docs, not of them.
  srcExclude: ['AGENTS.md', 'CLAUDE.md', 'CONVENTIONS.md', 'README.md'],
  // Mermaid is loaded on demand, in chunks of its own; its size is no warning.
  vite: { build: { chunkSizeWarningLimit: 4096 } },
  // A dead link fails the build (VitePress's default, kept on purpose).
  ignoreDeadLinks: false,
  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: '/nocturn/icon.svg' }],
    ['meta', { name: 'theme-color', content: '#0c0d0d' }],
  ],
  markdown: {
    theme: { light: 'github-light', dark: 'github-dark' },
    config(md) {
      // ```mermaid fences become <Mermaid>, drawn in the browser in the site's colours.
      const fence = md.renderer.rules.fence!
      md.renderer.rules.fence = (tokens, idx, options, env, self) => {
        const token = tokens[idx]
        if (token.info.trim() === 'mermaid') {
          return `<Mermaid code="${encodeURIComponent(token.content)}" />`
        }
        return fence(tokens, idx, options, env, self)
      }
    },
  },
  themeConfig: {
    logo: '/icon.svg',
    siteTitle: 'nocturn',
    nav: [
      { text: 'Get started', link: '/start/getting-started' },
      { text: 'Fundamentals', link: '/start/fundamentals/' },
      { text: 'Control', link: '/control/approvals/' },
      { text: 'Run', link: '/run/docker' },
      { text: 'Releases', link: `${repo}/releases` },
    ],
    sidebar,
    search: { provider: 'local' },
    socialLinks: [{ icon: 'github', link: repo }],
    editLink: { pattern: `${repo}/edit/main/docs/:path`, text: 'Edit this page on GitHub' },
    outline: { level: [2, 3], label: 'On this page' },
    footer: { message: 'nocturn is open source. Example hosts and people on these pages are made up.' },
  },
})
