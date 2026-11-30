import type { KindWords } from './kind';

export const NET: KindWords = {
  kind: 'net',
  label: 'Network access',
  ask: (t) => (t ? `Reach ${t}?` : 'Use the network?'),
};
