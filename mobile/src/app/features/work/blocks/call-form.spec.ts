import { describe, expect, it } from 'vitest';
import { argsOf, chipsFrom, fieldsOf, sameArgs } from './call-form';

const MAIL = {
  type: 'object',
  properties: {
    body: { type: 'string', description: 'Message text', format: 'markdown' },
    subject: { type: 'string' },
    to: { type: 'array', items: { type: 'string', format: 'email' } },
  },
  required: ['to', 'subject', 'body'],
};
const ARGS = JSON.stringify({ to: ['alice@example.com'], subject: 'Re: Dinner', body: 'Hi Alice' });

describe('a call as a form', () => {
  it('makes mail_send a to / subject / body form from its schema', () => {
    const f = fieldsOf(MAIL, ARGS);
    expect(f.map((x) => [x.key, x.kind])).toEqual([
      ['to', 'chips'],
      ['subject', 'text'],
      ['body', 'text'],
    ]);
    expect(f[0]).toMatchObject({ values: ['alice@example.com'], email: true });
    expect(f[1]).toMatchObject({ long: false });
    expect(f[2]).toMatchObject({ long: true, hint: 'Message text', format: 'markdown' });
    expect(f[1]).not.toHaveProperty('format');
  });

  it('knows an address by the schema alone, never by a parameter’s name', () => {
    const list = (items: object, more: object = {}): Record<string, unknown> => ({
      type: 'object',
      properties: { to: { type: 'array', items, ...more } },
    });
    const email = (schema: Record<string, unknown>) => fieldsOf(schema, '{"to":["a@x.de"]}')[0];
    expect(email(list({ type: 'string' }))).toMatchObject({ kind: 'chips', email: false });
    expect(email(list({ type: 'string', format: 'email' }))).toMatchObject({ kind: 'chips', email: true });
    expect(email(list({ type: 'string' }, { format: 'email' }))).toMatchObject({ kind: 'chips', email: true });
  });

  it('sends back what was edited, and knows when it is the same', () => {
    const f = fieldsOf(MAIL, ARGS).map((x) =>
      x.kind === 'chips' ? { ...x, values: [...x.values, 'bob@example.com'] } : x,
    );
    const { json, problem } = argsOf(f, ARGS);
    expect(problem).toBeNull();
    expect(JSON.parse(json)).toEqual({
      to: ['alice@example.com', 'bob@example.com'],
      subject: 'Re: Dinner',
      body: 'Hi Alice',
    });
    expect(sameArgs(argsOf(fieldsOf(MAIL, ARGS), ARGS).json, ARGS)).toBe(true);
    expect(sameArgs(json, ARGS)).toBe(false);
  });

  it('refuses a required list left empty', () => {
    const f = fieldsOf(MAIL, ARGS).map((x) => (x.kind === 'chips' ? { ...x, values: [] } : x));
    expect(argsOf(f, ARGS).problem).toMatch(/to needs at least one/);
  });

  it('falls back to keys with JSON values for what the schema does not describe', () => {
    const args = JSON.stringify({ url: 'https://x', headers: { a: 1 }, retries: 2 });
    const f = fieldsOf(undefined, args);
    expect(f.map((x) => [x.key, x.kind])).toEqual([
      ['headers', 'raw'],
      ['retries', 'raw'],
      ['url', 'raw'],
    ]);
    expect(JSON.parse(argsOf(f, args).json)).toEqual(JSON.parse(args));
    const broken = f.map((x) => (x.key === 'headers' && x.kind === 'raw' ? { ...x, value: '{nope' } : x));
    expect(argsOf(broken, args).problem).toMatch(/headers is not valid JSON/);
  });

  it('takes typed addresses as chips at commas and spaces', () => {
    expect(chipsFrom('a@x.de, b@y.de;c@z.de  ')).toEqual(['a@x.de', 'b@y.de', 'c@z.de']);
  });

  it('draws a list of files under the body, as rows, by the items’ format alone', () => {
    const schema = {
      ...MAIL,
      properties: {
        ...MAIL.properties,
        attachments: {
          type: 'array',
          items: {
            type: 'object',
            format: 'attachment',
            properties: { path: { type: 'string' }, ref: { type: 'string' }, name: { type: 'string' } },
          },
        },
      },
    };
    const files = [{ path: 'knowledge/rechnung.pdf' }, { ref: 'ab'.repeat(32), name: 'foto.jpg' }];
    const f = fieldsOf(schema, JSON.stringify({ ...JSON.parse(ARGS), attachments: files }));
    expect(f.map((x) => [x.key, x.kind])).toEqual([
      ['to', 'chips'],
      ['subject', 'text'],
      ['body', 'text'],
      ['attachments', 'files'],
    ]);
    expect(f[3]).toMatchObject({ values: files });
    // Removing one is an edit the arguments carry; removing the last leaves an empty list.
    const one = f.map((x) => (x.kind === 'files' ? { ...x, values: [files[1]] } : x));
    expect(JSON.parse(argsOf(one, ARGS).json).attachments).toEqual([files[1]]);
    expect(sameArgs(argsOf(one, ARGS).json, ARGS)).toBe(false);
    const none = f.map((x) => (x.kind === 'files' ? { ...x, values: [] } : x));
    expect(JSON.parse(argsOf(none, ARGS).json)).not.toHaveProperty('attachments');
    // A draft with no files still offers the list, to add one.
    expect(fieldsOf(schema, ARGS).at(-1)).toMatchObject({ kind: 'files', values: [] });
    // Anything that is not a list of file references is shown as the data it is.
    const odd = fieldsOf(schema, JSON.stringify({ ...JSON.parse(ARGS), attachments: [{ path: 1 }] }));
    expect(odd.find((x) => x.key === 'attachments')).toMatchObject({ kind: 'raw' });
    const extra = fieldsOf(schema, JSON.stringify({ ...JSON.parse(ARGS), attachments: [{ path: 'a', data: 'x' }] }));
    expect(extra.find((x) => x.key === 'attachments')).toMatchObject({ kind: 'raw' });
  });
});
