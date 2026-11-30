import { describe, expect, it } from 'vitest';
import { APP_ROUTES, routes } from './app.routes';

/** The information architecture's routes (.agents/docs/app-design/proposal.md, section 2). */
const PROPOSAL = [
  'chat',
  'chat/:id',
  'inbox',
  'inbox/:id',
  'automations',
  'automations/agent/:name',
  'automations/run/:id',
  'extensions',
  'extensions/:id',
  'extensions/add-mcp',
  'extensions/built-in/ssh',
  'extensions/built-in/mail',
  'extensions/built-in/source/:type',
  'extensions/built-in/source/:type/:name',
  'permissions',
  'permissions/node/:path',
  'permissions/request/:holder',
  'settings',
  'settings/devices',
  'settings/devices/:id',
  'settings/workspaces',
  'settings/workspaces/:name',
  'settings/notifications',
  'settings/voice',
];

describe('the routes', () => {
  it('register every page of the information architecture, each with a page to load', () => {
    for (const path of PROPOSAL) {
      const route = APP_ROUTES.find((r) => r.path === path);
      expect(route, path).toBeDefined();
      // That each loader resolves to its component is the compiler's check: `ng build` type-checks
      // every lazy import and its `.then(m => m.Page)`. Importing all pages here only timed the runner.
      expect(route!.loadComponent, path).toBeTypeOf('function');
    }
  });

  it('send an unknown address inside the app to the start page, never to Discover', () => {
    const wildcard = APP_ROUTES.at(-1)!;
    expect(wildcard).toMatchObject({ path: '**', redirectTo: 'chat' });
    expect(APP_ROUTES.find((r) => r.path === '')).toMatchObject({ redirectTo: 'chat' });
  });

  it('match add-mcp and the built-in extensions before an extension id would take them', () => {
    const paths = APP_ROUTES.map((r) => r.path);
    expect(paths.indexOf('extensions/add-mcp')).toBeLessThan(paths.indexOf('extensions/:id'));
    expect(paths.indexOf('extensions/built-in/ssh')).toBeLessThan(paths.indexOf('extensions/:id'));
  });

  it('give a pushed page its own route, never a query on its parent: one component would change its title with no transition', () => {
    const paths = APP_ROUTES.map((r) => r.path);
    expect(paths).toContain('settings/workspaces/:name');
    expect(paths.indexOf('settings/workspaces')).not.toBe(paths.indexOf('settings/workspaces/:name'));
  });

  it('hang the app routes under /app behind the connection guard', () => {
    const app = routes.find((r) => r.path === 'app')!;
    expect(app.children).toBe(APP_ROUTES);
    expect(app.canActivate?.length).toBe(1);
  });

  it('carry the conversation store each chat route binds to', () => {
    expect(APP_ROUTES.find((r) => r.path === 'chat/:id')!.data).toEqual({ kind: 'user' });
    expect(APP_ROUTES.find((r) => r.path === 'automations/run/:id')!.data).toEqual({ kind: 'agent' });
  });

  it('serve /dev/ui in a development build (the test build is one)', () => {
    expect(routes.some((r) => r.path === 'dev/ui')).toBe(true);
  });
});
