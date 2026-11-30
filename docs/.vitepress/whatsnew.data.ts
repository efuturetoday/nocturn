// "What's new" on the home page, read from the release-please changelogs at build time: the daemon's
// (../CHANGELOG.md) and the app's (../mobile/CHANGELOG.md). Newest three releases of both together.
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { defineLoader } from 'vitepress'

export interface Release {
  product: 'daemon' | 'app'
  version: string
  date: string
  breaking: boolean
  features: string[]
  fixes: string[]
  breakingNotes: string[]
  url: string
}

const files = [
  { product: 'daemon', tag: 'v', file: '../../CHANGELOG.md' },
  { product: 'app', tag: 'mobile-v', file: '../../mobile/CHANGELOG.md' },
] as const

const paths = files.map((f) => fileURLToPath(new URL(f.file, import.meta.url)))

// Drops the trailing "([#38](…))" and "([fe5ae10](…))" links of a bullet, and the bold scope marks.
function clean(text: string): string {
  let t = text.trim()
  const trail = /\s*\(\[[^\]]*\]\([^)]*\)\)\s*$/
  while (trail.test(t)) t = t.replace(trail, '')
  return t.replace(/^\*\*([^*]+):\*\*\s*/, '$1: ').replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
}

export function parse(markdown: string, product: Release['product'], tag: string): Release[] {
  const out: Release[] = []
  let cur: Release | undefined
  let section = ''
  for (const line of markdown.split('\n')) {
    const h = /^## \[?(\d+\.\d+\.\d+[^\]\s)]*)\]?(?:\([^)]*\))?\s*\((\d{4}-\d{2}-\d{2})\)/.exec(line)
    if (h) {
      cur = { product, version: h[1], date: h[2], breaking: false, features: [], fixes: [], breakingNotes: [], url: `https://github.com/efuturetoday/nocturn/releases/tag/${tag}${h[1]}` }
      out.push(cur)
      section = ''
      continue
    }
    if (!cur) continue
    const s = /^### (.+)/.exec(line)
    if (s) {
      section = s[1].trim()
      continue
    }
    const b = /^\* (.+)/.exec(line)
    if (!b) continue
    const text = clean(b[1])
    if (section === 'Features') cur.features.push(text)
    else if (section === 'Bug Fixes') cur.fixes.push(text)
    else if (section.includes('BREAKING')) {
      cur.breaking = true
      cur.breakingNotes.push(text)
    }
  }
  return out
}

declare const data: Release[]
export { data }

export default defineLoader({
  watch: paths,
  load(): Release[] {
    const all = files.flatMap((f, i) => parse(readFileSync(paths[i], 'utf8'), f.product, f.tag))
    return all.sort((a, b) => b.date.localeCompare(a.date)).slice(0, 3)
  },
})
