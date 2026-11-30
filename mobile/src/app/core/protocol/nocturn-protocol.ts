/**
 * Nocturn wire protocol — TypeScript definitions.
 *
 * One WebSocket carries tagged JSON: the client sends `{cmd:"domain.action", …}`, the server sends
 * `{type:"domain.action", …}`. Discriminate on `cmd` (client) / `type` (server). Pairing and auth are
 * HTTP; every `/ws` connection carries a paired device's bearer. Nothing here grants authority: gated
 * effects still go through the workspace gate and out-of-band approval.
 *
 * Every message and value type is GENERATED from Go, which is their one definition (ADR-27):
 * `generated/view.ts` from internal/view (what a surface shows of a workspace), `generated/form.ts`
 * from internal/form (the form a person fills in) and
 * `generated/serve.ts` from internal/serve (the messages that carry it). Regenerate with `tygo
 * generate` at the repository root; CI fails on drift. What is written here is only what Go cannot
 * say: the unions a reader switches over.
 */

import type * as serve from './generated/serve';

export * from './generated/view';
export * from './generated/serve';
export * from './generated/widget';
export type { Schema as FormSchema, Property as FormProperty } from './generated/form';

/** Every event the server sends, discriminated on `type`. */
export type ServerEvent =
  | serve.ChatTurnStart
  | serve.ChatToken
  | serve.ChatThinking
  | serve.ChatTool
  | serve.ChatTurnEnd
  | serve.ChatRetried
  | serve.ChatSnapshot
  | serve.ChatList
  | serve.ChatConfigured
  | serve.ModelList
  | serve.AgentList
  | serve.WorkspaceList
  | serve.SkillList
  | serve.SkillBody
  | serve.PluginList
  | serve.PluginSettingsInfo
  | serve.GrantList
  | serve.SSHHostList
  | serve.SecretSourceList
  | serve.SecretSourceProviders
  | serve.MailAccount
  | serve.MailChecked
  | serve.SecretList
  | serve.SecretBound
  | serve.SecretCreated
  | serve.MCPList
  | serve.LibraryCatalog
  | serve.ChatActivity
  | serve.JoinList
  | serve.DeviceList
  | serve.ApprovalRequest
  | serve.ApprovalResolved
  | serve.ApprovalHistory
  | serve.NotificationList
  | serve.NotificationChanged
  | serve.PermissionTreeReply
  | serve.PermissionSaved
  | serve.PermissionChanged
  | serve.ChatDeleted
  | serve.AgentRequestInfo
  | serve.WorkList
  | serve.WorkGot
  | serve.WorkActed
  | serve.WorkRevisions
  | serve.WorkFiles
  | serve.WorkChanged
  | serve.Notification
  | serve.AuthAccounts
  | serve.AuthOpen
  | serve.AuthDone
  | serve.VoiceState
  | serve.VoiceSaid
  | serve.VoiceTool
  | serve.VoiceInterrupt
  | serve.WidgetList
  | serve.WidgetUpdate
  | serve.WidgetLayout
  | serve.WidgetRequestInfo
  | serve.WidgetControlResult
  | serve.ProfileInfo
  | serve.ErrorEvent;

/** Every command the app sends, discriminated on `cmd`. */
export type ClientCommand =
  | serve.ChatSubmit
  | serve.ChatOpen
  | serve.ChatListCmd
  | serve.ChatCancel
  | serve.ChatMarkRead
  | serve.ChatConfigure
  | serve.ChatRetry
  | serve.ModelListCmd
  | serve.AgentListCmd
  | serve.AgentFireCmd
  | serve.AgentStopCmd
  | serve.AgentRequestCmd
  | serve.AgentAcceptCmd
  | serve.ChatRename
  | serve.ChatDelete
  | serve.WorkspaceListCmd
  | serve.WorkspaceCreateCmd
  | serve.WorkspaceRenameCmd
  | serve.WorkspaceDeleteCmd
  | serve.WorkspaceReloadCmd
  | serve.SkillListCmd
  | serve.SkillReadCmd
  | serve.SkillEnableCmd
  | serve.SkillRemoveCmd
  | serve.PluginListCmd
  | serve.PluginRemoveCmd
  | serve.PluginSettingsCmd
  | serve.PluginConfigureCmd
  | serve.GrantListCmd
  | serve.GrantForgetCmd
  | serve.SSHHostListCmd
  | serve.SSHHostForgetCmd
  | serve.SecretSourceListCmd
  | serve.SecretSourceProvidersCmd
  | serve.MailShowCmd
  | serve.MailSetupCmd
  | serve.MailCheckCmd
  | serve.MailRemoveCmd
  | serve.SecretSourceAddCmd
  | serve.SecretSourceUpdateCmd
  | serve.SecretSourceRemoveCmd
  | serve.SecretSourceSyncCmd
  | serve.SecretListCmd
  | serve.SecretBindCmd
  | serve.SecretCreateCmd
  | serve.MCPListCmd
  | serve.MCPAddCmd
  | serve.MCPRemoveCmd
  | serve.LibraryListCmd
  | serve.LibraryRefreshCmd
  | serve.LibraryInstallCmd
  | serve.JoinListCmd
  | serve.DeviceListCmd
  | serve.DeviceForgetCmd
  | serve.ApprovalResolve
  | serve.ApprovalHistoryCmd
  | serve.NotificationListCmd
  | serve.NotificationMarkReadCmd
  | serve.PermissionTreeCmd
  | serve.PermissionSetCmd
  | serve.PermissionClearCmd
  | serve.PermissionEndCmd
  | serve.WorkListCmd
  | serve.WorkGetCmd
  | serve.WorkCreateCmd
  | serve.WorkUpdateCmd
  | serve.WorkAnswerCmd
  | serve.WorkSayCmd
  | serve.WorkActionCmd
  | serve.WorkRevisionsCmd
  | serve.WorkFilesCmd
  | serve.WorkRestoreCmd
  | serve.WorkCollectionCreateCmd
  | serve.WorkCollectionUpdateCmd
  | serve.WorkCollectionDeleteCmd
  | serve.WidgetListCmd
  | serve.WidgetCreateCmd
  | serve.WidgetSetCmd
  | serve.WidgetNameCmd
  | serve.WidgetAcceptCmd
  | serve.WidgetTemplateCmd
  | serve.WidgetControlCmd
  | serve.WidgetLayoutCmd
  | serve.ProfileGetCmd
  | serve.ProfileSetCmd
  | serve.ProfileGrantCmd
  | serve.AuthListCmd
  | serve.AuthBeginCmd
  | serve.AuthCallbackCmd
  | serve.PresenceSet
  | serve.VoiceWake
  | serve.VoiceEnd
  | serve.VoiceCredit
  | serve.VoiceSpeech
  | serve.VoiceBarge;

/** The reserved option id that refuses (hitl.DenyOption). Never one of an ApprovalRequest's own
    options; anything the daemon did not offer refuses, so there is no value that approves by accident. */
export const DENY_OPTION = 'deny';
