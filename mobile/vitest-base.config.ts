import { defineConfig } from 'vitest/config';

// Read by `ng test` (angular.json: test.options.runnerConfig). Ionic's Angular package imports
// `@ionic/core/components` as a directory, which Node's ESM loader refuses; letting Vite transform
// Ionic (and Stencil under it) resolves that, so a spec can render a page with ion-header and
// ion-content in it.
export default defineConfig({
  test: {
    server: { deps: { inline: [/@ionic\//, /@stencil\//, /ionicons/] } },
  },
});
