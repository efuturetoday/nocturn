import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { Component, signal } from '@angular/core';
import { ConnectionService } from '../../core/services/connection.service';
import { NStatusStrip, stripKind } from './status-strip';

@Component({ template: '' })
class Blank {}

describe('stripKind', () => {
  it('says nothing outside /app, whatever the socket does', () => {
    for (const u of ['/discover', '/discover?pair=1', '/']) {
      expect(stripKind(u, false, null)).toBeNull();
      expect(stripKind(u, false, 'ws://homelab:8765/ws')).toBeNull();
    }
  });
  it('is offline on /app pages once the socket drops', () => {
    expect(stripKind('/app/inbox', false, 'ws://homelab:8765/ws')).toBe('offline');
    expect(stripKind('/app/inbox', true, 'ws://homelab:8765/ws')).toBeNull();
  });
  it('shows the demo notice while connected to the demo', () => {
    expect(stripKind('/app/chat', true, 'ws://demo:8765/ws')).toBe('demo');
  });
});

describe('NStatusStrip', () => {
  const connected = signal(true);
  function setup() {
    connected.set(true);
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: 'discover', component: Blank },
          { path: 'app/inbox', component: Blank },
        ]),
        {
          provide: ConnectionService,
          useValue: { connected, state: signal('reconnecting'), currentUrl: signal('ws://homelab:8765/ws') },
        },
      ],
    });
    return TestBed.inject(Router);
  }

  it('is absent on Discover and offline on /app when the socket drops', async () => {
    const router = setup();
    const f = TestBed.createComponent(NStatusStrip);
    await router.navigateByUrl('/discover');
    connected.set(false);
    f.detectChanges();
    expect(f.nativeElement.querySelector('n-strip')).toBeNull();
    await router.navigateByUrl('/app/inbox');
    f.detectChanges();
    expect(f.nativeElement.querySelector('n-strip.offline')).not.toBeNull();
  });
});
