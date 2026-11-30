import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { IonContent, NavController } from '@ionic/angular/standalone';
import { NPageBody, NPageHeader } from '../../shared/ui';
import { AddMcpForm } from './add-mcp-form';

/** Add an MCP server by address, as a page for a link; the Extensions page opens the same form as a sheet. */
@Component({
  selector: 'app-add-mcp',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonContent, NPageHeader, NPageBody, AddMcpForm],
  template: `
    <n-page-header heading="Add an MCP server" sub="By address" back="/app/extensions" />
    <ion-content>
      <n-page-body><app-add-mcp-form (added)="done()" /></n-page-body>
    </ion-content>
  `,
  styleUrl: './add-mcp.page.scss',
  host: { class: 'ion-page' },
})
export class AddMcpPage {
  private readonly nav = inject(NavController);

  protected done(): void {
    void this.nav.navigateBack('/app/extensions');
  }
}
