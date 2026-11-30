import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import type { SecretSource } from '../../../core/protocol/nocturn-protocol';
import { demoSourceProviders } from '../../../core/demo/data/settings';
import {
  type AddState,
  type SecretSourceEdit,
  type SecretSourceForm,
  SecretSourceService,
} from '../../../core/services/secret-source.service';
import { SourceEditForm } from './source-edit-form';
import { SourceForm } from './source-form';

const VW = demoSourceProviders()[0];
const HOME: SecretSource = {
  name: 'vault-home',
  type: 'bitwarden',
  settings: { url: 'https://vault.home.example', collection: 'nocturn', organization: 'Household' },
  syncSeconds: 300,
  credentials: true,
  state: 'connected',
  items: 3,
  secrets: 3,
};

/** The fake service the forms talk to, and what they sent. */
function fakeSources(privateConn = true) {
  const added: SecretSourceForm[] = [];
  const edits: { name: string; edit: SecretSourceEdit }[] = [];
  const add = signal<AddState>({ kind: 'idle' });
  const update = signal<AddState>({ kind: 'idle' });
  return {
    added,
    edits,
    service: {
      demo: signal(false),
      private: signal(privateConn),
      sources: signal([HOME]),
      add,
      update,
      resetAdd: () => add.set({ kind: 'idle' }),
      resetUpdate: () => update.set({ kind: 'idle' }),
      addSource: (f: SecretSourceForm) => added.push(f),
      updateSource: (name: string, edit: SecretSourceEdit) => edits.push({ name, edit }),
    },
  };
}

// The forms' state as a person leaves it: values and credentials by name.
type Filled = { values: { set(v: Record<string, string>): void; (): Record<string, string> } };
type WithCreds = Filled & { creds: { set(v: Record<string, string>): void } };

describe('adding a source, drawn from its provider', () => {
  function setup(privateConn = true) {
    const fake = fakeSources(privateConn);
    TestBed.configureTestingModule({ providers: [{ provide: SecretSourceService, useValue: fake.service }] });
    const f = TestBed.createComponent(SourceForm);
    f.componentRef.setInput('provider', VW);
    f.detectChanges();
    return { fake, f, form: f.componentInstance as unknown as WithCreds & { submit(): void } };
  }

  it('draws the provider’s settings and its credentials as write-only fields', () => {
    const { f } = setup();
    const text = (f.nativeElement as HTMLElement).textContent ?? '';
    for (const label of [
      'Server',
      'Collection',
      'Organisation',
      'Name',
      'Sync',
      'API key client ID',
      'Master password',
    ])
      expect(text).toContain(label);
    const secrets = (f.nativeElement as HTMLElement).querySelectorAll('input[type=password]');
    expect(secrets.length).toBe(4);
  });

  it('offers a name made of the settings, and sends settings and credentials apart', () => {
    const { fake, f, form } = setup();
    form.values.set({ url: 'https://vault.office.example', collection: 'Ops' });
    f.detectChanges();
    expect(form.values()['name']).toBe('vault-ops');
    form.creds.set({ client_id: 'user.1', client_secret: 's', email: 'e@x', master_password: 'pw' });
    form.submit();
    expect(fake.added).toEqual([
      {
        type: 'bitwarden',
        name: 'vault-ops',
        replace: undefined,
        settings: { url: 'https://vault.office.example', collection: 'Ops' },
        sync: undefined, // the form's default, the daemon's too
        credentials: { client_id: 'user.1', client_secret: 's', email: 'e@x', master_password: 'pw' },
      },
    ]);
  });

  it('sends nothing while a credential is missing, nor over a connection that is not private', () => {
    const { fake, form } = setup();
    form.values.set({ url: 'https://vault.office.example', collection: 'Ops' });
    form.creds.set({ client_id: 'user.1', client_secret: 's', email: 'e@x' });
    form.submit();
    expect(fake.added).toEqual([]);

    TestBed.resetTestingModule();
    const lan = setup(false);
    lan.form.values.set({ url: 'https://vault.office.example', collection: 'Ops' });
    lan.form.creds.set({ client_id: 'user.1', client_secret: 's', email: 'e@x', master_password: 'pw' });
    lan.form.submit();
    expect(lan.fake.added).toEqual([]);
  });
});

describe('editing a source, drawn from its provider', () => {
  function setup() {
    const fake = fakeSources(false);
    TestBed.configureTestingModule({ providers: [{ provide: SecretSourceService, useValue: fake.service }] });
    const f = TestBed.createComponent(SourceEditForm);
    f.componentRef.setInput('source', HOME);
    f.componentRef.setInput('provider', VW);
    f.detectChanges();
    return { fake, f, form: f.componentInstance as unknown as Filled & { submit(): void } };
  }

  it('shows the server it may not change, and sends only what changed, over any connection', () => {
    const { fake, f, form } = setup();
    const el = f.nativeElement as HTMLElement;
    expect(el.querySelector('n-fact')?.textContent).toContain('vault.home.example');
    expect(el.querySelectorAll('input[type=password]').length).toBe(0);
    form.values.set({ ...form.values(), name: 'home', collection: 'family', organization: '', sync: '15m' });
    form.submit();
    expect(fake.edits).toEqual([
      {
        name: 'vault-home',
        edit: { newName: 'home', sync: '15m', settings: { collection: 'family', organization: '' } },
      },
    ]);
  });
});
