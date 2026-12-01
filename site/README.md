# Q v2 Cloudflare Pages Landing Site

Static site for **Q v2** styled with the same OKLCH sapphire/slate design tokens and UI conventions as `web/src/index.css`, split cleanly across 4 top-nav routes: `/` (Home), `/architecture/` (Architecture), `/guide/` (User Manual & ACP Guide), and `/download/` (Download & Quick Start).

## Cloudflare Pages Deployment Settings

- **Root directory:** `site`
- **Build command:** *(leave empty)*
- **Build output directory:** `.`
- **Custom domain:** `q.saturday.ne.kr`

> Note: `web/` in the `v2` branch holds the React + Vite frontend embedded into `bin/q` and `bin/q-desktop`, while `site/` contains the zero-build static landing page for Cloudflare Pages.

## Local Preview

```powershell
npx serve site
```

or with Python:

```powershell
python -m http.server 8080 --directory site
```
