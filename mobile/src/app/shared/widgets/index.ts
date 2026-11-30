/**
 * What a live block carries beside its drawing (ADR-38, ADR-40): a renderer per control kind in one
 * registry (registry.ts), mounted in a live block's row by `app-block` (shared/blocks), the sheet a
 * request is reviewed in, and a watch's review (that sheet with what the watch does), which every place
 * a pending watch is shown opens. The views themselves are block kinds (shared/blocks/registry.ts). Nothing
 * here names a plugin or an integration.
 */
export { BLOCK_CONTROLS, type BlockControlKind, type ControlAnswerUse } from './registry';
export type { BlockControlRenderer, UseControl } from './renderer';
export { WidgetRequestSheet, requestLines, type RequestLine } from './request-sheet';
export { WatchReview } from './watch-review';
export { watchWords, conditionWords, actionWords, type WatchWords } from './watch-words';
