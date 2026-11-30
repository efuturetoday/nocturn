<script setup lang="ts">
// The newest releases of the daemon and the app, from the changelogs (whatsnew.data.ts).
import { data } from '../../whatsnew.data'

const releases = data
// Features first, else fixes; at most six.
const bullets = (r: (typeof data)[number]) => (r.features.length ? r.features : r.fixes).slice(0, 6)
const label = (r: (typeof data)[number]) => (r.product === 'app' ? 'App' : 'Daemon')
// Inline `code` in a bullet; everything else as text.
const html = (s: string) =>
  s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/`([^`]+)`/g, '<code>$1</code>')
</script>

<template>
  <ul class="n-news">
    <li v-for="r in releases" :key="r.product + r.version">
      <time>{{ r.date }}</time>
      <span>
        <strong>{{ label(r) }} {{ r.version }}</strong>
        <em v-if="r.breaking" class="n-news-breaking"> breaking</em>
        <ul>
          <li v-for="b in bullets(r)" :key="b" v-html="html(b)" />
        </ul>
        <a :href="r.url">All changes →</a>
      </span>
    </li>
  </ul>
</template>
