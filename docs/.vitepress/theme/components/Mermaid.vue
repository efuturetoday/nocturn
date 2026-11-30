<script setup lang="ts">
// A mermaid diagram in the app's look: hairline boxes, ink text at body size, ink arrows, no
// shadows. Drawn in the browser once IBM Plex has loaded (mermaid measures every label, so it must
// measure the font it will be shown in), and drawn again when the site's mode changes. SVG text
// labels (htmlLabels off), so no page CSS can reach into a label after it was measured. Shown at its
// natural size; a diagram wider than the column scrolls, its text never shrinks.
// The ```mermaid fence becomes this component (see config.mts); `code` is URI-encoded source.
import { useData } from 'vitepress'
import { onMounted, ref, watch } from 'vue'

const props = defineProps<{ code: string }>()
const { isDark } = useData()
const svg = ref('')
let seq = 0

const FONT = '"IBM Plex Sans", system-ui, sans-serif'

function palette(dark: boolean) {
  const ink = dark ? '#e8e5de' : '#121212'
  const bg = dark ? '#0c0d0d' : '#f2f1ed'
  const box = dark ? '#151616' : '#fbfbf9'
  const line = dark ? '#a6a39c' : '#4a4946'
  const rule = dark ? '#4a4946' : '#a6a39c'
  return {
    darkMode: dark,
    fontFamily: FONT,
    fontSize: '15px',
    background: bg,
    mainBkg: box,
    primaryColor: box,
    primaryTextColor: ink,
    primaryBorderColor: rule,
    secondaryColor: box,
    secondaryTextColor: ink,
    secondaryBorderColor: rule,
    tertiaryColor: box,
    tertiaryTextColor: ink,
    tertiaryBorderColor: rule,
    nodeBorder: rule,
    nodeTextColor: ink,
    textColor: ink,
    titleColor: ink,
    lineColor: line,
    defaultLinkColor: line,
    edgeLabelBackground: bg,
    clusterBkg: 'transparent',
    clusterBorder: rule,
    // sequence diagrams
    actorBkg: box,
    actorBorder: rule,
    actorTextColor: ink,
    actorLineColor: rule,
    signalColor: line,
    signalTextColor: ink,
    labelBoxBkgColor: box,
    labelBoxBorderColor: rule,
    labelTextColor: ink,
    loopTextColor: ink,
    noteBkgColor: bg,
    noteBorderColor: rule,
    noteTextColor: ink,
    activationBkgColor: box,
    activationBorderColor: rule,
    altSectionBkgColor: 'transparent',
    sequenceNumberColor: bg,
  }
}

async function render() {
  if (document.fonts) {
    await Promise.all([document.fonts.load(`400 15px ${FONT}`), document.fonts.load(`600 15px ${FONT}`)]).catch(
      () => undefined,
    )
    await document.fonts.ready
  }
  const mermaid = (await import('mermaid')).default
  mermaid.initialize({
    startOnLoad: false,
    securityLevel: 'strict',
    theme: 'base',
    look: 'classic',
    themeVariables: palette(isDark.value),
    fontFamily: FONT,
    flowchart: { htmlLabels: false, curve: 'linear', useMaxWidth: false, padding: 12, nodeSpacing: 36, rankSpacing: 40 },
    sequence: {
      useMaxWidth: false,
      mirrorActors: false,
      actorFontFamily: FONT,
      messageFontFamily: FONT,
      noteFontFamily: FONT,
      actorFontSize: 15,
      messageFontSize: 15,
      noteFontSize: 14,
      boxMargin: 8,
      messageMargin: 28,
      actorMargin: 24,
      width: 104,
      height: 44,
    },
  })
  const id = `mermaid-${Math.random().toString(36).slice(2)}-${seq++}`
  const { svg: out } = await mermaid.render(id, decodeURIComponent(props.code))
  svg.value = out
}

function draw() {
  render().catch((err) => console.error('mermaid:', err))
}

onMounted(draw)
watch(isDark, draw)
</script>

<template>
  <div class="n-mermaid" v-html="svg"></div>
</template>
