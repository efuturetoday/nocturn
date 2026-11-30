import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { IonContent } from '@ionic/angular/standalone';
import { NPageBody } from './page-body';
import { NPageHeader } from './page-header';
import { NState } from './state';

/**
 * What a registered route shows until its slice builds the page (proposal.md, section 6). Every
 * route of the information architecture exists from slice 0 on, so a slice replaces its own page
 * component and never touches app.routes.ts.
 */
@Component({
  selector: 'n-placeholder-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonContent, NPageHeader, NPageBody, NState],
  template: `
    <n-page-header [heading]="heading()" [sub]="sub()" [back]="back()" />
    <ion-content>
      <n-page-body>
        <n-state
          kind="empty"
          count="…"
          title="Not built yet"
          [text]="'Slice ' + slice() + ' of the redesign builds this page.'"
        />
        @if (detail()) {
          <p class="detail">{{ detail() }}</p>
        }
      </n-page-body>
    </ion-content>
  `,
  styleUrl: './placeholder-page.scss',
  host: { class: 'ion-page' },
})
export class NPlaceholderPage {
  readonly heading = input.required<string>();
  readonly sub = input<string>();
  readonly slice = input.required<string>();
  /** The parent's URL for a pushed page. */
  readonly back = input<string>();
  /** What the route was opened with (an id), shown so a deep link can be checked. */
  readonly detail = input<string>();
}
