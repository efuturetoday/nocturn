import { ATTACHMENTS_BLOCK } from './attachments-block';
import { CALL_BLOCK } from './call-block';
import { CHECKLIST_BLOCK } from './checklist-block';
import { FACTS_BLOCK } from './facts-block';
import { IMAGES_BLOCK } from './images-block';
import { LINKS_BLOCK } from './links-block';
import { MARKDOWN_BLOCK } from './markdown-block';
import { PLACE_BLOCK } from './place-block';
import { STEPS_BLOCK } from './steps-block';
import type { WorkBlockKind } from './work-block';

/**
 * Every kind of block an item's layout is made of, by the name the daemon's registry gives it
 * (internal/work, `BlockKinds`): the one place a kind is named. A new kind is a component file beside
 * these and a line here; `app-work-blocks` draws nothing for a kind not listed.
 */
export const WORK_BLOCKS: Readonly<Record<string, WorkBlockKind>> = {
  images: IMAGES_BLOCK,
  facts: FACTS_BLOCK,
  checklist: CHECKLIST_BLOCK,
  steps: STEPS_BLOCK,
  markdown: MARKDOWN_BLOCK,
  links: LINKS_BLOCK,
  place: PLACE_BLOCK,
  attachments: ATTACHMENTS_BLOCK,
  call: CALL_BLOCK,
};
