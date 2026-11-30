/**
 * The secrets a consumer can be given (ADR-28), as a credential's sheet lists them: entries of
 * nocturn's own vault, items of the household's Vaultwarden ("vault-home", each by its item's name),
 * and a credential an extension keeps in its own shard. Never a value. Portainer has no token, and
 * one Vaultwarden item may go to its host, so its sheet shows both the field and a kept one. Choosing one (`secret.bind`) is answered by the domain that owns the consumer
 * (extensions for an MCP server, widgets for a plugin); making one (`secret.create`) carries a value,
 * and the demo refuses it as it refuses adding a secret source: sample data is not where values go.
 */

import type { SecretChoice } from '../../protocol/nocturn-protocol';
import type { DemoContext, DemoDomain } from '../demo-domain';

export function demoSecretChoices(): SecretChoice[] {
  return [
    {
      alias: 'portainer-api',
      type: 'note',
      source: 'vault-home',
      label: 'Portainer API',
      destinations: ['portainer.home.example'],
    },
    { alias: 'vault/grafana', type: 'value', source: 'vault', destinations: ['grafana.home.example'] },
    {
      alias: 'home-assistant',
      type: 'login',
      source: 'vault-home',
      label: 'Home Assistant',
      destinations: ['hass.home.example'],
    },
    {
      alias: 'vault/tankerkoenig',
      type: 'value',
      source: 'vault',
      destinations: ['creativecommons.tankerkoenig.de'],
    },
    {
      alias: 'ext/fuel-prices/apikey',
      type: 'credential',
      source: 'extension',
      owner: 'fuel-prices',
      label: 'Tankerkönig API key',
      destinations: ['creativecommons.tankerkoenig.de'],
    },
    {
      alias: 'router-admin',
      type: 'login',
      source: 'vault-home',
      label: 'Router admin',
      destinations: [],
      warning: 'the item has no http(s) URI: set one in vault-home to name its host',
    },
  ];
}

export function secretsDomain(ctx: DemoContext): DemoDomain {
  const choices = demoSecretChoices();
  return {
    handle(cmd) {
      switch (cmd.cmd) {
        case 'secret.list':
          // The demo connection counts as private, so a credential's sheet shows its field whole; a
          // create is refused anyway, and the app sends none in demo mode.
          ctx.soon({ type: 'secret.list', ws: cmd.ws, items: choices.map((c) => ({ ...c })), private: true });
          return true;
        case 'secret.create':
          ctx.soon({ type: 'error', text: 'secret.create: Making a secret is unavailable in demo mode.' });
          return true;
      }
      return false;
    },
  };
}
