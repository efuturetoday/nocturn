import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { NId } from './id';

/**
 * A section head: a cap label, a hairline that fills the line, then an optional cap count or an
 * underlined link on the right ("ALL RUNS"). The link is a real button and emits `follow`.
 * A head that names something gives the name as `ident`: `MCP · portainer`, the name as written
 * (`n-id`), never in capitals.
 */
@Component({
  selector: 'n-section-head',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NId],
  template: `
    <h2 class="label">{{ label() }}@if (ident()) {<span aria-hidden="true"> · </span><n-id>{{ ident() }}</n-id>}</h2>
    <span class="rule" aria-hidden="true"></span>
    @if (link()) {
      <button type="button" class="link" (click)="follow.emit()">{{ link() }}</button>
    } @else if (count() !== undefined) {
      <span class="count">{{ count() }}</span>
    }
  `,
  styleUrl: './section-head.scss',
})
export class NSectionHead {
  readonly label = input.required<string>();
  /** The identifier the section is about (a server, a plugin), after the label. */
  readonly ident = input<string>();
  readonly count = input<string | number>();
  readonly link = input<string>();
  /** The link was followed. */
  readonly follow = output<void>();
}
