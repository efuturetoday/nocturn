/**
 * The app's own components (a-spec.md, section 2). Ionic gives behaviour; these give the look.
 * Each declares its tokens on :host (--n-<component>-*) and reads layer-2 roles otherwise.
 * `/dev/ui` (dev builds) shows every one of them; slices use them and do not edit this folder.
 * Not here: the rich text editor (`./rich-text`, `NRichText`), imported by its path, because it
 * brings the Markdown renderer (marked), which this barrel would put into the first bundle.
 */
export * from './types';
export { NLed } from './led';
export { NTrack } from './track';
export { NLedCell } from './led-cell';
export { NSectionHead } from './section-head';
export { NRow } from './row';
export { NLogLine } from './log-line';
export { NSwitch3 } from './switch3';
export { NSelect } from './select';
export { NOptions } from './options';
export { NToggle } from './toggle';
export { NButton, type ButtonKind } from './button';
export { NKey } from './key';
export { NPlus } from './plus';
export { NId } from './id';
export { NClearKey } from './clear-key';
export { NSearch } from './search';
export { NHoldButton, HOLD_MS } from './hold-button';
export { NAnswer } from './answer';
export { NNote } from './note';
export { NStrip, type StripKind } from './strip';
export { NStatusStrip, serverName, stripKind } from './status-strip';
export { NState } from './state';
export { NTabs } from './tabs';
export { NPager, NPane, PAGER_EDGE, MENU_EDGE } from './pager';
export { NSheet, NSheetFoot, NFact, breakParts, sheetOptions } from './sheet';
export { confirmDestructive, type Confirmation } from './confirm';
export { NMeter } from './meter';
export { NPageHeader } from './page-header';
export { NPageBody, type PageBodyEnd } from './page-body';
export { NPlaceholderPage } from './placeholder-page';
