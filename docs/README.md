# nocturn documentation

**Read it at <https://efuturetoday.github.io/nocturn/>.**

This folder is the source of that site, a [VitePress](https://vitepress.dev) project. The pages are
grouped by product area: `start/`, `talk/`, `work/`, `control/`, `extend/`, `run/`, and the home
page is `index.md`. Files in `public/` are served as they are (the Library's `catalog.json`, the QR
codes, `android/`, the screenshots in `images/`).

```sh
cd docs
npm ci --ignore-scripts
npx vitepress dev . --port 5180     # http://localhost:5180/nocturn/
npm run docs:build                  # fails on a dead link
```

Writing a page: [CONVENTIONS.md](CONVENTIONS.md) and [AGENTS.md](AGENTS.md).
