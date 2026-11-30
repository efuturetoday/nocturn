import { TestBed } from '@angular/core/testing';
import { ModalController } from '@ionic/angular/standalone';
import { describe, expect, it, vi } from 'vitest';
import { AddressSheet } from './address-sheet';

function setup() {
  const dismiss = vi.fn();
  TestBed.configureTestingModule({ providers: [{ provide: ModalController, useValue: { dismiss } }] });
  const f = TestBed.createComponent(AddressSheet);
  f.detectChanges();
  const el: HTMLElement = f.nativeElement;
  const type = (name: string, v: string) => {
    const i = el.querySelector<HTMLInputElement>(`input[name=${name}]`)!;
    i.value = v;
    i.dispatchEvent(new Event('input'));
    f.detectChanges();
  };
  const submit = () => {
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    f.detectChanges();
  };
  return { el, dismiss, type, submit };
}

describe('address sheet', () => {
  it('has labelled host and port fields, the port defaulting to the daemon default', () => {
    const { el } = setup();
    expect(el.querySelectorAll('label.field').length).toBe(2);
    expect(el.querySelector<HTMLInputElement>('input[name=port]')!.value).toBe('8080');
  });

  it('asks for a host instead of dismissing with nothing', () => {
    const { el, dismiss, submit } = setup();
    submit();
    expect(dismiss).not.toHaveBeenCalled();
    expect(el.querySelector('.error')!.textContent).toContain('address');
  });

  it('refuses a port that is not one', () => {
    const { el, dismiss, type, submit } = setup();
    type('host', 'homelab');
    type('port', '99999');
    submit();
    expect(dismiss).not.toHaveBeenCalled();
    expect(el.querySelector('.error')!.textContent).toContain('port');
  });

  it('dismisses with the address of a host on the LAN: plain ws://', () => {
    const { dismiss, type, submit } = setup();
    type('host', ' 192.168.1.20 ');
    submit();
    expect(dismiss).toHaveBeenCalledWith({ url: 'ws://192.168.1.20:8080/ws', host: '192.168.1.20' }, 'connect');
  });

  it('takes an https:// address as TLS on 443, and says so before connecting', () => {
    const { el, dismiss, type, submit } = setup();
    type('host', 'https://nocturn.home.example');
    expect(el.querySelector<HTMLInputElement>('input[name=port]')!.value).toBe('443');
    expect(el.querySelector('.where')!.textContent).toContain('TLS');
    expect(el.querySelector('.where code')!.textContent).toBe('wss://nocturn.home.example/ws');
    submit();
    expect(dismiss).toHaveBeenCalledWith(
      { url: 'wss://nocturn.home.example/ws', host: 'nocturn.home.example' },
      'connect',
    );
  });

  it('keeps a port typed by hand, and carries the code of a pasted pairing link', () => {
    const { dismiss, type, submit } = setup();
    type('port', '8443');
    type('host', 'https://nocturn.home.example/#c=204815');
    submit();
    expect(dismiss).toHaveBeenCalledWith(
      { url: 'wss://nocturn.home.example:8443/ws', host: 'nocturn.home.example', code: '204815' },
      'connect',
    );
  });
});
