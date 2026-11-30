import { Routes } from '@angular/router';

/**
 * Routes that exist in a development build only: `/dev/ui`, every shared component in one page, and
 * `/dev/glances`, every glyph and ambience a glance may carry.
 * angular.json replaces this file with dev-routes.prod.ts in production, so the page is not built.
 */
export const DEV_ROUTES: Routes = [
  { path: 'dev/ui', loadComponent: () => import('./dev/ui-gallery.page').then((m) => m.UiGalleryPage) },
  { path: 'dev/glances', loadComponent: () => import('./dev/glances.page').then((m) => m.GlancesPage) },
];
