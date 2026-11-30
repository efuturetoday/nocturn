import type { KindWords } from './kind';

export const IMAGE: KindWords = {
  kind: 'image',
  label: 'Making a picture',
  ask: (t) => (t ? `Make a picture with ${t}?` : 'Make a picture?'),
};
