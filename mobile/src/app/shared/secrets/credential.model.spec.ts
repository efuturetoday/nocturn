import { describe, expect, it } from 'vitest';
import type { SecretChoice } from '../../core/protocol/nocturn-protocol';
import { choiceName, choiceWhere, credentialState, nounOf, phraseOf } from './credential.model';

const SOURCES = [{ name: 'vault-home', title: 'Vaultwarden' }];
const ITEM: SecretChoice = {
  alias: 'portainer-api',
  type: 'note',
  source: 'vault-home',
  label: 'Portainer API',
  destinations: ['portainer.home.example'],
};
const VAULT: SecretChoice = { alias: 'vault/grafana', type: 'value', source: 'vault', destinations: ['g.example'] };
const SHARD: SecretChoice = {
  alias: 'ext/fuel-prices/apikey',
  type: 'credential',
  source: 'extension',
  owner: 'fuel-prices',
  label: 'Tankerkönig API key',
  destinations: ['creativecommons.tankerkoenig.de'],
};
const where = (c: SecretChoice) => choiceWhere(c, SOURCES, (e) => (e === 'fuel-prices' ? 'Fuel prices' : e));

describe('a secret as a person reads it', () => {
  it('is named as its source names it, else by its alias without the store', () => {
    expect(choiceName(ITEM)).toBe('Portainer API');
    expect(choiceName(SHARD)).toBe('Tankerkönig API key');
    expect(choiceName(VAULT)).toBe('grafana');
  });

  it('says where it is kept: the vault, the extension by its title, a source by kind and name', () => {
    expect(where(VAULT)).toBe('nocturn’s vault');
    expect(where(SHARD)).toBe('Fuel prices');
    expect(where(ITEM)).toBe('Vaultwarden · vault-home');
    expect(choiceWhere({ ...ITEM, source: 'office' }, SOURCES)).toBe('office');
  });
});

describe('how a credential stands', () => {
  const choices = [ITEM, VAULT];
  it('is missing until it has something', () => {
    expect(credentialState({}, choices, where)).toEqual({ led: 'ask', word: 'missing' });
  });

  it('is set from nocturn’s vault without naming the entry', () => {
    expect(credentialState({ alias: 'vault/grafana' }, choices, where)).toEqual({
      led: 'allow',
      word: 'set',
      where: 'nocturn’s vault',
    });
  });

  it('names a kept secret and where it is', () => {
    expect(credentialState({ alias: 'portainer-api' }, choices, where)).toEqual({
      led: 'allow',
      word: 'Portainer API',
      where: 'Vaultwarden · vault-home',
    });
  });

  it('says a value kept with the consumer, and a secret that cannot be used', () => {
    expect(credentialState({ set: true, keptBy: 'portainer' }, choices, where)).toEqual({
      led: 'allow',
      word: 'set',
      where: 'kept with portainer',
    });
    expect(credentialState({ alias: 'portainer-api', unusable: true }, choices, where)).toEqual({
      led: 'ask',
      word: 'Portainer API cannot be used',
    });
  });
});

describe('the consumer’s word', () => {
  it('is lower-cased in a sentence when it is one word, kept when it is a name', () => {
    expect(phraseOf('Token')).toBe('token');
    expect(phraseOf('Tankerkönig API key')).toBe('Tankerkönig API key');
  });

  it('gives a key its last word', () => {
    expect(nounOf('Token')).toBe('token');
    expect(nounOf('Tankerkönig API key')).toBe('key');
    expect(nounOf('Grafana API')).toBe('API');
  });
});
