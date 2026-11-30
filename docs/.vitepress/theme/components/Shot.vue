<script setup lang="ts">
// A screenshot of the app in the site's own mode: <name>-light.webp in light, <name>-dark.webp in
// dark, both from public/images/. `wide` is a desktop shot, which takes the column's full width.
import { withBase } from 'vitepress'

defineProps<{ name: string; alt: string; caption?: string; wide?: boolean }>()
</script>

<template>
  <figure class="n-shot" :class="{ wide }">
    <img class="only-light" :src="withBase(`/images/${name}-light.webp`)" :alt="alt" loading="lazy" decoding="async" />
    <img class="only-dark" :src="withBase(`/images/${name}-dark.webp`)" :alt="alt" loading="lazy" decoding="async" />
    <figcaption v-if="caption">{{ caption }}</figcaption>
  </figure>
</template>
