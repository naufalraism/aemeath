import { defineConfig } from 'vitepress'

export default defineConfig({
  base: '/aemeath/', // the site is served from https://naufalraism.github.io/aemeath/
  head: [['link', { rel: 'icon', type: 'image/svg+xml', href: '/aemeath/logo.svg' }]],
  cleanUrls: true,
  title: "Aemeath",
  description: "Write your API once in Go. Get the docs, the TypeScript client and the Zod schemas.",
  themeConfig: {
    logo: '/logo.svg',
    nav: [
      { text: 'Home', link: '/' },
      { text: 'Guide', link: '/guide/getting-started' },
      { text: 'CLI', link: '/cli/overview' },
      { text: 'GitHub', link: 'https://github.com/naufalraism/aemeath' }
    ],
    sidebar: [
      {
        text: 'Introduction',
        items: [
          { text: 'Getting Started', link: '/guide/getting-started' },
          { text: 'Tutorial: notes API', link: '/guide/tutorial' },
          { text: 'Routing', link: '/guide/routing' },
          { text: 'Validation', link: '/guide/validation' },
          { text: 'Forms & uploads', link: '/guide/forms' },
          { text: 'Middleware & security', link: '/guide/middleware' },
          { text: 'Authentication', link: '/guide/auth' },
          { text: 'Databases', link: '/guide/database' },
          { text: 'Realtime: SSE & WebSocket', link: '/guide/realtime' },
          { text: 'Logging, metrics & tracing', link: '/guide/observability' },
          { text: 'Plugins', link: '/guide/plugins' },
          { text: 'Background jobs', link: '/guide/jobs' },
          { text: 'TypeScript, Zod & hooks', link: '/guide/typescript' },
          { text: 'Mobile apps', link: '/guide/mobile' },
          { text: 'Testing', link: '/guide/testing' },
          { text: 'Deploy & production', link: '/guide/deploy' },
          { text: 'Protecting against DDoS', link: '/guide/ddos' },
          { text: 'Comparison', link: '/guide/comparison' },
          { text: 'Compatibility promise', link: '/guide/compatibility' }
        ]
      },
      {
        text: 'Aemeath CLI',
        items: [
          { text: 'Overview', link: '/cli/overview' },
          { text: 'Creating a project', link: '/cli/new' },
          { text: 'Generating code', link: '/cli/generate' },
          { text: 'Development server & TypeScript', link: '/cli/dev' },
          { text: 'Checking a project', link: '/cli/inspect' },
          { text: 'Upgrading the framework', link: '/cli/upgrade' }
        ]
      }
    ],
    socialLinks: [
      { icon: 'github', link: 'https://github.com/naufalraism/aemeath' }
    ],
    // Full-text search over every page, built into the static site (no
    // outside service): the box in the top bar, or Ctrl+K / "/".
    search: { provider: 'local' },
    footer: {
      message: 'Released under the MIT License.',
      copyright: 'Copyright © 2026 Naufal Raism'
    }
  }
})
