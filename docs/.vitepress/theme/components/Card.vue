<script setup lang="ts">
// One card: a bold name, a one-line benefit (the slot) and "Learn more →". The whole card is the link.
import { withBase } from 'vitepress'
import { computed } from 'vue'

const props = defineProps<{ title: string; href: string; cta?: string }>()
const external = computed(() => /^https?:/.test(props.href))
const to = computed(() => (external.value ? props.href : withBase(props.href)))
</script>

<template>
  <a class="n-card" :href="to" :target="external ? '_blank' : undefined" :rel="external ? 'noreferrer' : undefined">
    <span class="n-card-title">{{ title }}</span>
    <span class="n-card-body"><slot /></span>
    <span class="n-card-cta">{{ cta ?? 'Learn more' }} →</span>
  </a>
</template>
