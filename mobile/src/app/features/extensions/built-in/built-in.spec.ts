import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { demoMailbox, demoSourceProviders, demoSSHHosts, demoSSHKeys } from '../../../core/demo/data/settings';
import type { SecretSource } from '../../../core/protocol/nocturn-protocol';
import { MailService } from '../../../core/services/mail.service';
import { SecretSourceService } from '../../../core/services/secret-source.service';
import { SshHostService } from '../../../core/services/ssh-host.service';
import { BuiltInExtensions } from './built-in';

const HOME: SecretSource = {
  name: 'vault-home',
  type: 'bitwarden',
  settings: { url: 'https://vault.home.example', collection: 'nocturn' },
  state: 'connected',
  syncSeconds: 300,
  credentials: true,
  items: 1,
  secrets: 1,
};

function rows(sources: SecretSource[]) {
  TestBed.configureTestingModule({
    providers: [
      {
        provide: SshHostService,
        useValue: { loaded: signal(true), keys: signal(demoSSHKeys()), hosts: signal(demoSSHHosts(Date.now())) },
      },
      { provide: MailService, useValue: { loaded: signal(true), mailbox: signal(demoMailbox()) } },
      {
        provide: SecretSourceService,
        useValue: { loaded: signal(true), sources: signal(sources), providers: signal(demoSourceProviders()) },
      },
    ],
  });
  return TestBed.inject(BuiltInExtensions).rows();
}

describe('the built-in extensions', () => {
  it('are SSH, Mail and one per provider the daemon names, each with its connections', () => {
    const r = rows([HOME]);
    expect(r.map((b) => [b.title, b.path.join('/'), b.sub, b.cell?.word])).toEqual([
      ['SSH', 'ssh', 'nas.home.example:2222', '1 host'],
      ['Mail', 'mail', 'ich@home.example', 'Set up'],
      ['Vaultwarden', 'source/bitwarden', 'vault-home', '1 source'],
    ]);
  });

  it('say a failing source in the provider’s row', () => {
    const r = rows([{ ...HOME, state: 'rejected' }]);
    expect(r[2].cell).toEqual({ state: 'danger', word: 'Failing' });
  });
});
