import { describe, expect, it } from 'vitest';
import { daemonAddress, defaultPortOf, httpBase } from './daemon-url';

describe('a typed address', () => {
  it('stays plain ws:// on the LAN and loopback, as before', () => {
    expect(daemonAddress('192.168.1.20', 8080)?.url).toBe('ws://192.168.1.20:8080/ws');
    expect(daemonAddress('homelab.local', 8080)?.url).toBe('ws://homelab.local:8080/ws');
    expect(daemonAddress('127.0.0.1')?.url).toBe('ws://127.0.0.1:8080/ws');
    expect(daemonAddress('demo', 8765)?.url).toBe('ws://demo:8765/ws');
    expect(daemonAddress('http://192.168.1.20:9000/')?.url).toBe('ws://192.168.1.20:9000/ws');
  });

  it('is TLS behind a reverse proxy: https:// or port 443 means wss://', () => {
    expect(daemonAddress('https://nocturn.home.example')?.url).toBe('wss://nocturn.home.example/ws');
    expect(daemonAddress('https://nocturn.home.example', 443)?.url).toBe('wss://nocturn.home.example/ws');
    expect(daemonAddress('https://nocturn.home.example:8443/')?.url).toBe('wss://nocturn.home.example:8443/ws');
    expect(daemonAddress('wss://Nocturn.Home.Example/ws')?.url).toBe('wss://nocturn.home.example/ws');
    expect(daemonAddress('nocturn.home.example', 443)?.url).toBe('wss://nocturn.home.example/ws');
    expect(daemonAddress('nocturn.home.example:443')?.url).toBe('wss://nocturn.home.example/ws');
    // Its HTTP side (pairing, push, attachments) follows: https.
    expect(httpBase(daemonAddress('https://nocturn.home.example')!.url)).toBe('https://nocturn.home.example');
  });

  it('takes the link nocturn pair printed, scheme and code with it', () => {
    expect(daemonAddress('https://nocturn.home.example/#c=204815')).toEqual({
      url: 'wss://nocturn.home.example/ws',
      host: 'nocturn.home.example',
      code: '204815',
    });
    expect(daemonAddress('http://192.168.1.20:8080/#c=204815')?.code).toBe('204815');
  });

  it('refuses what is no address', () => {
    expect(daemonAddress('')).toBeNull();
    expect(daemonAddress('ftp://x.example')).toBeNull();
    expect(daemonAddress('https://')).toBeNull();
    expect(daemonAddress('x.example', 70000)).toBeNull();
  });

  it('means a port before one is typed: the one written, 443 for https, else 8080', () => {
    expect(defaultPortOf('192.168.1.20')).toBe(8080);
    expect(defaultPortOf('https://nocturn.home.example')).toBe(443);
    expect(defaultPortOf('https://nocturn.home.example:8443/x')).toBe(8443);
    expect(defaultPortOf('homelab:9000')).toBe(9000);
    expect(defaultPortOf('[::1]:7000')).toBe(7000);
  });
});
