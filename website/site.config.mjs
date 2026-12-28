// The one place that says where the site lives and where the repository is.
//
// SITE_URL is the only value to change when the site moves:
//   SITE_URL=https://tabularia.org/                        → served at the root (the default)
//   SITE_URL=https://jumpasaservice.github.io/Tabularia/   → served under /Tabularia/
// The base path the pages are built for is derived from it.

const siteUrl = (process.env.SITE_URL || 'https://tabularia.org/').replace(/\/?$/, '/')

export const site = {
  url: siteUrl,
  baseURL: new URL(siteUrl).pathname,
  repo: 'https://github.com/JumpAsAService/Tabularia',
  branch: process.env.SITE_REPO_BRANCH || 'main',
  // the installer for one computer, published on its own (app/utils/downloads.ts has its files)
  installerRepo: 'https://github.com/JumpAsAService/Tabularia-easy-installer',
  dockerHub: 'https://hub.docker.com/u/jumpasaservice',
  // Cloudflare Web Analytics: the site's token (public, it is in every page), from the
  // workflow's SITE_ANALYTICS_TOKEN (a repository variable). Empty = no analytics at all.
  // No cookies and no personal data: visits, pages, countries.
  analyticsToken: (process.env.SITE_ANALYTICS_TOKEN || '').trim(),
  // the site's privacy and cookie policies, hosted by iubenda; iubenda.js (plugins/iubenda.client.ts) opens them
  // in a lightbox, and without it they are plain links to the policy pages
  privacyPolicy: 'https://www.iubenda.com/privacy-policy/78100421',
  cookiePolicy: 'https://www.iubenda.com/privacy-policy/78100421/cookie-policy',
  // iubenda's cookie banner and consent record (Privacy Controls and Cookie Solution),
  // configured in the iubenda dashboard; it must sit in every page's <head>
  cookieBanner: 'https://embeds.iubenda.com/widgets/26a6d9fe-df4a-401c-afa9-908ae962d85c.js',
}
