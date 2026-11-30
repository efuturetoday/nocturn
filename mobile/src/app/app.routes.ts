import { Routes } from '@angular/router';
import { connectionGuard } from './core/guards/connection.guard';
import { DEV_ROUTES } from './dev-routes';
import { DEMO_SITE } from './core/demo/demo-site';

/**
 * Every route of the app (.agents/docs/app-design/proposal.md, section 2), each pointing at a page
 * in the feature folder of the slice that owns it. A slice replaces its own page component and never
 * edits this file; a page not built yet is a placeholder (shared/ui/placeholder-page.ts).
 *
 * Discover sits outside the app shell. Everything else lives under `app`, inside the ShellPage's
 * ion-router-outlet, so the drawer is reachable from every screen. A route below a top-level page
 * (an agent, a run, an extension, a node, a device) is a pushed page with a back button.
 *
 * `:id` and friends bind to component inputs via withComponentInputBinding(). `data.kind` selects
 * which conversation store the chat page binds to (user chats or agent runs).
 */
export const APP_ROUTES: Routes = [
  // The start page: an empty chat. The chat id is client-minted, so a fresh chat navigates straight
  // to chat/:id.
  { path: 'chat', loadComponent: () => import('./features/home/home.page').then((m) => m.HomePage) },
  {
    path: 'chat/:id',
    data: { kind: 'user' },
    loadComponent: () => import('./features/chat/chat.page').then((m) => m.ChatPage),
  },
  { path: 'inbox', loadComponent: () => import('./features/inbox/inbox.page').then((m) => m.InboxPage) },
  {
    path: 'inbox/:id',
    loadComponent: () => import('./features/inbox/inbox-item.page').then((m) => m.InboxItemPage),
  },
  {
    path: 'work',
    loadComponent: () => import('./features/work/work.page').then((m) => m.WorkPage),
  },
  // Before work/:id, which would otherwise take "all" or "c" for an id.
  {
    path: 'work/all',
    loadComponent: () => import('./features/work/work.page').then((m) => m.WorkAllPage),
  },
  {
    path: 'work/c/:id',
    loadComponent: () => import('./features/work/work.page').then((m) => m.WorkCollectionPage),
  },
  {
    path: 'work/:id',
    loadComponent: () => import('./features/work/item.page').then((m) => m.WorkItemPage),
  },
  {
    path: 'automations',
    loadComponent: () => import('./features/automations/automations.page').then((m) => m.AutomationsPage),
  },
  {
    path: 'automations/agent/:name',
    loadComponent: () => import('./features/automations/agent.page').then((m) => m.AgentPage),
  },
  {
    path: 'automations/run/:id',
    data: { kind: 'agent' },
    loadComponent: () => import('./features/automations/run.page').then((m) => m.RunPage),
  },
  {
    path: 'extensions',
    loadComponent: () => import('./features/extensions/extensions.page').then((m) => m.ExtensionsPage),
  },
  // Before extensions/:id, which would otherwise take "add-mcp" for an id.
  {
    path: 'extensions/add-mcp',
    loadComponent: () => import('./features/extensions/add-mcp.page').then((m) => m.AddMcpPage),
  },
  // The built-in extensions (SSH, Mail, a secret-source provider), each with its connections. Before
  // extensions/:id, which would otherwise take "built-in" for an id.
  {
    path: 'extensions/built-in/ssh',
    loadComponent: () => import('./features/extensions/built-in/ssh.page').then((m) => m.SshPage),
  },
  {
    path: 'extensions/built-in/mail',
    loadComponent: () => import('./features/extensions/built-in/mail.page').then((m) => m.MailPage),
  },
  {
    path: 'extensions/built-in/source/:type',
    loadComponent: () =>
      import('./features/extensions/built-in/source-provider.page').then((m) => m.SourceProviderPage),
  },
  {
    path: 'extensions/built-in/source/:type/:name',
    loadComponent: () => import('./features/extensions/built-in/source.page').then((m) => m.SecretSourcePage),
  },
  {
    path: 'extensions/:id',
    loadComponent: () => import('./features/extensions/extension.page').then((m) => m.ExtensionPage),
  },
  {
    path: 'permissions',
    loadComponent: () => import('./features/permissions/tree.page').then((m) => m.PermissionTreePage),
  },
  {
    path: 'permissions/node/:path',
    loadComponent: () => import('./features/permissions/node.page').then((m) => m.PermissionNodePage),
  },
  {
    path: 'permissions/request/:holder',
    loadComponent: () => import('./features/permissions/request.page').then((m) => m.PermissionRequestPage),
  },
  {
    path: 'settings',
    loadComponent: () => import('./features/settings/settings.page').then((m) => m.SettingsPage),
  },
  {
    path: 'settings/household',
    loadComponent: () => import('./features/settings/household.page').then((m) => m.HouseholdPage),
  },
  {
    path: 'settings/devices',
    loadComponent: () => import('./features/settings/devices.page').then((m) => m.DevicesPage),
  },
  {
    path: 'settings/devices/:id',
    loadComponent: () => import('./features/settings/device.page').then((m) => m.DevicePage),
  },
  {
    path: 'settings/workspaces',
    loadComponent: () => import('./features/workspaces/workspace-list.page').then((m) => m.WorkspaceListPage),
  },
  {
    path: 'settings/workspaces/:name',
    loadComponent: () => import('./features/workspaces/workspace.page').then((m) => m.WorkspacePage),
  },
  {
    path: 'settings/notifications',
    loadComponent: () => import('./features/settings/notifications.page').then((m) => m.NotificationsPage),
  },
  {
    path: 'settings/voice',
    loadComponent: () => import('./features/settings/voice.page').then((m) => m.VoiceSettingsPage),
  },
  { path: '', redirectTo: 'chat', pathMatch: 'full' },
  // Inside the app an unknown address lands on the start page, never on Discover: a wrong link must
  // not look like a lost connection.
  { path: '**', redirectTo: 'chat' },
];

/**
 * Where the app starts: Discover, or on the demo site (demo-site.ts) the app itself, which the
 * connection guard opens on the demo. There Discover is no place to be — there is no server to find
 * and no pairing to do — so its address (where "Disconnect" leads) goes back into the demo too.
 */
const START = DEMO_SITE ? 'app' : 'discover';

export const routes: Routes = [
  { path: '', redirectTo: START, pathMatch: 'full' },
  DEMO_SITE
    ? { path: 'discover', redirectTo: START }
    : {
        path: 'discover',
        loadComponent: () => import('./features/discover/discover.page').then((m) => m.DiscoverPage),
      },
  {
    path: 'app',
    canActivate: [connectionGuard],
    loadComponent: () => import('./features/shell/shell.page').then((m) => m.ShellPage),
    children: APP_ROUTES,
  },
  // `/dev/ui` in a development build; nothing in production (angular.json swaps the file).
  ...DEV_ROUTES,
  { path: '**', redirectTo: START },
];
