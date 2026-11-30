import type { KindWords } from './kind';

/** A file of the workspace another tool reads to send it on (a mail's attachment), decided as
    file_read is. */
export const FILE_READ: KindWords = {
  kind: 'file.read',
  label: 'File read',
  ask: (t) => (t ? `Send ${t} on?` : 'Send a file on?'),
};
