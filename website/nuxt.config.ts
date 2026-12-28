import { existsSync } from 'node:fs'
import { resolve } from 'node:path'
import { site } from './site.config.mjs'
import GithubSlugger from 'github-slugger'
import { githubHeadingIds, PUBLIC_DOC_ASSET_DIRS, rewriteMarkdownLinks } from './lib/doc-links.mjs'
import { isPublished } from './lib/repo-files.mjs'
import { groupOsSections } from './lib/os-tabs.mjs'
import { enhanceProse } from './lib/prose-blocks.mjs'

const repoRoot = resolve(__dirname, '..')

export default defineNuxtConfig({
  compatibilityDate: '2026-10-01',
  devtools: { enabled: false },
  telemetry: false,
  ssr: true,

  modules: ['@nuxt/content'],

  app: {
    baseURL: site.baseURL,
    buildAssetsDir: '_nuxt/',
    head: {
      htmlAttrs: { lang: 'en' },
      charset: 'utf-8',
      viewport: 'width=device-width, initial-scale=1',
      meta: [
        { name: 'theme-color', content: '#0B0E14', media: '(prefers-color-scheme: dark)' },
        { name: 'theme-color', content: '#F3F5F9', media: '(prefers-color-scheme: light)' },
        { name: 'color-scheme', content: 'dark light' },
      ],
      link: [
        { rel: 'icon', type: 'image/svg+xml', href: `${site.baseURL}favicon.svg` },
        { rel: 'icon', type: 'image/png', sizes: '32x32', href: `${site.baseURL}favicon-32.png` },
        { rel: 'apple-touch-icon', href: `${site.baseURL}apple-touch-icon.png` },
      ],
      script: [
        // theme before first paint: the visitor's choice, else the system's, else dark
        {
          innerHTML: "try{var t=localStorage.getItem('tabularia-site-theme');if(t==='light'||t==='dark')document.documentElement.dataset.theme=t}catch(e){}",
          tagPosition: 'head',
        },
        // data-js: scripts run (the docs' copy buttons, tabs…). Then the system the docs'
        // Windows / Linux / macOS tabs open on, before first paint:
        // the visitor's last choice, else the browser's system (components/content/OsTabs.vue)
        {
          innerHTML: "document.documentElement.dataset.js='';try{var o=localStorage.getItem('tabularia-site-os')}catch(e){}if(o!=='windows'&&o!=='linux'&&o!=='macos'){var p=(navigator.userAgentData&&navigator.userAgentData.platform)||navigator.platform||navigator.userAgent||'';o=/^win|windows/i.test(p)?'windows':/mac|iphone|ipad|ipod/i.test(p)?'macos':'linux'}document.documentElement.dataset.os=o",
          tagPosition: 'head',
        },
        // iubenda's cookie banner (site.config.mjs), first thing in <head> as iubenda asks
        { src: site.cookieBanner, tagPosition: 'head' as const, tagPriority: 'critical' as const },
        // Cloudflare Web Analytics, only with a token: cookieless, counts visits and pages
        ...(site.analyticsToken
          ? [{ src: 'https://static.cloudflareinsights.com/beacon.min.js', defer: true,
               'data-cf-beacon': JSON.stringify({ token: site.analyticsToken }), tagPosition: 'bodyClose' as const }]
          : []),
      ],
    },
  },

  css: ['~/assets/css/tokens.css', '~/assets/css/base.css', '~/assets/css/prose.css', '~/assets/css/landing.css'],

  runtimeConfig: {
    public: {
      siteUrl: site.url,
      repo: site.repo,
      branch: site.branch,
      dockerHub: site.dockerHub,
      installerRepo: site.installerRepo,
      analytics: Boolean(site.analyticsToken),
      privacyPolicy: site.privacyPolicy,
      cookiePolicy: site.cookiePolicy,
    },
  },

  content: {
    experimental: { sqliteConnector: 'native' },
    watch: { enabled: true },
    renderer: {
      anchorLinks: { h2: true, h3: true, h4: true },
    },
    build: {
      markdown: {
        toc: { depth: 3, searchDepth: 2 },
        highlight: {
          // the light theme is the high-contrast one: github-light's red and orange fall under
          // WCAG AA (4.5:1) on the code blocks' ground
          theme: { default: 'github-dark-dimmed', light: 'github-light-high-contrast' },
          langs: ['bash', 'shellscript', 'dockerfile', 'dotenv', 'json', 'python', 'sql', 'yaml', 'ini', 'toml', 'js', 'ts', 'http', 'xml', 'jinja', 'diff'],
        },
      },
    },
  },

  hooks: {
    // Fix the links of the repository's Markdown before it is parsed (see lib/doc-links.mjs).
    'content:file:beforeParse' (ctx: any) {
      const { file, collection } = ctx
      const id = String(file.id || '')
      if (!id.endsWith('.md')) return
      let repoPath: string | null = null
      if (collection.name === 'readme') {
        repoPath = 'README.md'
      } else if (collection.name === 'docs') {
        // id is "<collection>/<prefix>/<file>": "docs/docs/deploy/kubernetes.md"
        const rel = id.replace(/^docs\/docs\//, '')
        // pages written for the site (website/content) are written as if they sat in docs/,
        // so their links resolve the same way
        repoPath = 'docs/' + rel
      }
      if (!repoPath) return
      file.body = rewriteMarkdownLinks(String(file.body), repoPath, { repoRoot, site })
    },
    // GitHub's heading ids, so the docs' own anchors keep working on the site
    'content:file:afterParse' (ctx: any) {
      githubHeadingIds(ctx.content, GithubSlugger)
      // "#### Windows" / "#### Linux" / "#### macOS" blocks become tabs (lib/os-tabs.mjs)
      groupOsSections(ctx.content)
      // site-only touches: "On this page" for narrow screens, … (lib/prose-blocks.mjs)
      enhanceProse(ctx.content)
      // a folder's README is the folder's page: /docs/examples/keycloak
      if (typeof ctx.content.path === 'string') ctx.content.path = ctx.content.path.replace(/\/readme$/, '')
      // the file the page comes from, for "Edit this page": only when it is (or will be) on GitHub
      const id = String(ctx.file?.id || '')
      const rel = id.replace(/^docs\/docs\//, '')
      const source = ctx.collection?.name === 'readme'
        ? 'README.md'
        : existsSync(resolve(repoRoot, 'docs', rel)) ? `docs/${rel}` : `website/content/${rel}`
      ctx.content.meta = { ...(ctx.content.meta || {}), source: isPublished(repoRoot, source) ? source : null }
    },
  },

  nitro: {
    preset: 'static',
    // the folders of docs/ served as files (diagrams, the walkthrough's screenshots)
    publicAssets: PUBLIC_DOC_ASSET_DIRS.map(d => ({ dir: resolve(repoRoot, 'docs', d), baseURL: d, maxAge: 0 })),
    prerender: {
      crawlLinks: true,
      failOnError: true,
      routes: ['/', '/docs', '/search.json', '/sitemap.xml', '/robots.txt', '/404.html'],
    },
  },

  experimental: {
    // fetch a page's payload when the visitor shows interest in its link, not for every visible link
    defaults: { nuxtLink: { prefetchOn: { visibility: false, interaction: true } } },
  },

  vite: {
    build: { cssCodeSplit: true },
    // the brand files are read from ../brand
    server: { fs: { allow: [repoRoot] } },
  },
})
