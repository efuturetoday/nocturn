<script setup lang="ts">
// An example prompt and what happens: "Ask: <prompt>", then the outcome in the slot.
defineProps<{ q: string }>()
</script>

<template>
  <div class="n-ask">
    <p class="n-ask-q"><span class="n-ask-label">Ask</span><em>{{ q }}</em></p>
    <div class="n-ask-a"><slot /></div>
  </div>
</template>
