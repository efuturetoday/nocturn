<script setup lang="ts">
// A grid of cards, optionally under a cap label (a card group on the home page).
defineProps<{ title?: string; cols?: 2 | 3 | 4 }>()
</script>

<template>
  <section class="n-card-group">
    <h3 v-if="title" class="n-card-group-title">{{ title }}</h3>
    <div class="n-card-grid" :class="`cols-${cols ?? 3}`"><slot /></div>
  </section>
</template>
