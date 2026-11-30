import type { KindWords } from './kind';

export const MAIL_SEND: KindWords = {
  kind: 'mail.send',
  label: 'Sending mail',
  ask: (t) => (t ? `Send a mail to ${t}?` : 'Send a mail?'),
};
