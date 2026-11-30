import { ChangeDetectionStrategy, Component } from '@angular/core';

/**
 * An identifier inside a cap label: a host, a tool, an agent, a server, a device. A cap label is set
 * in capitals; an identifier never is (a-spec, principle 3). It keeps the label's size and weight and
 * drops its capitals and tracking: `MCP · portainer`, `REMOTE · claude-desktop`, `MCP github`.
 * Section heads (`ident`), tabs (`Choice.ident`) and the approval sheet's line use it; so does any
 * cap label that names something.
 */
@Component({
  selector: 'n-id',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: '<ng-content />',
  styleUrl: './id.scss',
})
export class NId {}
