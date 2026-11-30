import { Component, ChangeDetectionStrategy } from '@angular/core';
import { IonApp, IonRouterOutlet } from '@ionic/angular/standalone';
import { VoiceScreenComponent } from './features/voice/voice-screen';
import { ApprovalsComponent } from './features/approvals/approvals';

@Component({
  selector: 'app-root',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonApp, IonRouterOutlet, VoiceScreenComponent, ApprovalsComponent],
  template: `
    <ion-app>
      <ion-router-outlet />
      <!-- Global overlays: float over every route. Connection state is a strip under each header. -->
      <!-- The approval sheet comes after the voice screen: a question from elsewhere raised mid-call is
           answered on top. The voice's own question is asked on the voice screen. -->
      <app-voice-screen />
      <app-approvals />
    </ion-app>
  `,
})
export class App {}
