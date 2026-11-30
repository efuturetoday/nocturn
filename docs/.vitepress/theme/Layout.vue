<script setup lang="ts">
// The default layout, with the page's type (frontmatter `type`) as a label above its title.
import DefaultTheme from 'vitepress/theme-without-fonts'
import { useData } from 'vitepress'
import { computed } from 'vue'

const { frontmatter } = useData()
const labels: Record<string, string> = {
  overview: 'Overview',
  tutorial: 'Quickstart',
  'how-to': 'How-to',
  reference: 'Reference',
  explanation: 'Concept',
  troubleshooting: 'Troubleshooting',
}
const type = computed(() => labels[frontmatter.value.type as string])
</script>

<template>
  <DefaultTheme.Layout>
    <template #doc-before>
      <p v-if="type" class="page-type"><span class="led" aria-hidden="true"></span>{{ type }}</p>
    </template>
  </DefaultTheme.Layout>
</template>
