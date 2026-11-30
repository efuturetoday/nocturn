import type { KindWords } from './kind';

export const PROFILE: KindWords = {
  kind: 'profile',
  label: 'Household profile',
  ask: (t) => (t ? `Change ${t} in the household profile?` : 'Change the household profile?'),
};
