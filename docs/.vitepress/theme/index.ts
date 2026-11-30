// The default theme in the app's "Instrument" look (.agents/docs/app-design/a-spec.md): the app's
// stone neutrals, green and amber only as state lights, IBM Plex Sans and Mono bundled from
// @fontsource, hairlines instead of shadows. Inter is left out (theme-without-fonts).
import DefaultTheme from 'vitepress/theme-without-fonts'
import type { Theme } from 'vitepress'

import '@fontsource/ibm-plex-sans/400.css'
import '@fontsource/ibm-plex-sans/500.css'
import '@fontsource/ibm-plex-sans/600.css'
import '@fontsource/ibm-plex-mono/400.css'
import '@fontsource/ibm-plex-mono/500.css'
import '@fontsource/ibm-plex-mono/600.css'
import './style.css'

import Layout from './Layout.vue'
import Card from './components/Card.vue'
import CardGrid from './components/CardGrid.vue'
import Shot from './components/Shot.vue'
import Mermaid from './components/Mermaid.vue'
import Ask from './components/Ask.vue'
import WhatsNew from './components/WhatsNew.vue'

export default {
  extends: DefaultTheme,
  Layout,
  enhanceApp({ app }) {
    app.component('Card', Card)
    app.component('CardGrid', CardGrid)
    app.component('Shot', Shot)
    app.component('Mermaid', Mermaid)
    app.component('Ask', Ask)
    app.component('WhatsNew', WhatsNew)
  },
} satisfies Theme
