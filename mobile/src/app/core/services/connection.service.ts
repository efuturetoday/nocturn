import { Injectable, signal, computed } from '@angular/core';
import type { ClientCommand, ServerEvent } from '../protocol/nocturn-protocol';
import { DemoSocket, type SocketLike } from '../demo/demo-socket';
import { isDemoUrl } from '../demo/is-demo';

export type ConnectionState = 'disconnected' | 'connecting' | 'connected' | 'reconnecting';

/** A registered server-event listener; call the returned fn to unsubscribe. */
type EventListener = (event: ServerEvent) => void;

/** A binary frame from the daemon: speech, the only thing on this socket that is not JSON. */
type BinaryListener = (frame: ArrayBuffer) => void;

const BACKOFF_BASE_MS = 500;
const BACKOFF_CAP_MS = 30_000;

/**
 * ConnectionService owns THE one WebSocket to a nocturn daemon. It auto-reconnects with
 * exponential backoff + jitter and demuxes inbound `ServerEvent`s to registered listeners.
 *
 * It is deliberately decoupled from the domain services: WorkspaceService / ChatService
 * register via `onEvent()` and react to `state` — so ConnectionService depends on neither
 * (no circular DI). The control plane is STATE SYNC, not RPC: commands are fire-and-forget;
 * authoritative state arrives as pushed events. Consumers resync on (re)connect.
 *
 * The socket itself is the only thing that varies: a `demo` host opens the in-app `DemoSocket`
 * instead (see `core/demo/`), which speaks the same protocol from a script. Everything below —
 * state, backoff, demux — is blind to which one it got.
 */
@Injectable({ providedIn: 'root' })
export class ConnectionService {
  private ws: SocketLike | null = null;
  private url = '';
  private manualClose = false;
  private attempt = 0;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private readonly listeners = new Set<EventListener>();
  private readonly binaryListeners = new Set<BinaryListener>();

  private readonly _state = signal<ConnectionState>('disconnected');
  /** The live connection state (drives UI + consumer resync effects). */
  readonly state = this._state.asReadonly();
  readonly connected = computed(() => this._state() === 'connected');

  private readonly _currentUrl = signal<string | null>(null);
  readonly currentUrl = this._currentUrl.asReadonly();

  private readonly _authError = signal<string | null>(null);
  /** Set to the failed ws URL when the daemon rejects the bearer (close code 4401). */
  readonly authError = this._authError.asReadonly();

  /** Clear the auth-error latch once the app has handled it (e.g. after routing to pair). */
  clearAuthError(): void {
    this._authError.set(null);
  }

  /** Register a server-event listener. Returns an unsubscribe fn. */
  onEvent(fn: EventListener): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  /** Register a listener for binary frames (voice audio). Returns an unsubscribe fn. */
  onBinary(fn: BinaryListener): () => void {
    this.binaryListeners.add(fn);
    return () => this.binaryListeners.delete(fn);
  }

  private token = '';

  /**
   * Connect to `ws://host:port/ws` with the pairing bearer. The bearer rides as `?token=` because
   * browsers/Capacitor can't set an Authorization header on the ws handshake (the daemon reads
   * either). Replaces any existing connection.
   */
  connect(url: string, token: string): void {
    this.disconnect();
    this.manualClose = false;
    this.url = url;
    this.token = token;
    this._currentUrl.set(url);
    this.attempt = 0;
    this.open();
  }

  /**
   * Force an immediate reconnect attempt if we have a target and aren't already connected/opening
   * — used when the app returns to the foreground (iOS suspends the socket in the background and
   * the backoff timer may be paused/long). No-op if never connected or already live.
   */
  reconnectNow(): void {
    if (!this.url || this.manualClose) return;
    if (this.ws && (this.ws.readyState === WebSocket.OPEN || this.ws.readyState === WebSocket.CONNECTING)) return;
    this.clearTimer();
    this.attempt = 0;
    this.open();
  }

  /** Close the socket and stop reconnecting. */
  disconnect(): void {
    this.manualClose = true;
    this.clearTimer();
    if (this.ws) {
      this.ws.onopen = this.ws.onclose = this.ws.onerror = this.ws.onmessage = null;
      try {
        this.ws.close();
      } catch {
        /* already closing */
      }
      this.ws = null;
    }
    this._state.set('disconnected');
  }

  /** Send a command. Fire-and-forget: dropped if not currently open (consumer resyncs). */
  send(cmd: ClientCommand): void {
    if (this.ws && this.ws.readyState === WebSocket.OPEN) {
      this.ws.send(JSON.stringify(cmd));
    }
  }

  /** Send a binary frame (microphone audio). Dropped if the socket is not open, like a command. */
  sendBinary(frame: ArrayBuffer): void {
    if (this.ws && this.ws.readyState === WebSocket.OPEN) {
      this.ws.send(frame);
    }
  }

  private open(): void {
    this._state.set(this.attempt === 0 ? 'connecting' : 'reconnecting');
    let ws: SocketLike;
    try {
      const u = new URL(this.url);
      if (this.token) u.searchParams.set('token', this.token);
      ws = isDemoUrl(this.url) ? new DemoSocket() : new WebSocket(u.toString());
    } catch {
      this.scheduleReconnect();
      return;
    }
    ws.binaryType = 'arraybuffer';
    this.ws = ws;

    ws.onopen = () => {
      this.attempt = 0;
      this._state.set('connected');
    };
    ws.onmessage = (ev) => this.dispatch(ev.data);
    ws.onerror = () => {
      /* the close handler drives reconnect */
    };
    ws.onclose = (ev) => {
      this.ws = null;
      if (this.manualClose) return;
      // The daemon signals a bad/expired bearer by accepting the upgrade then closing with the
      // app code 4401 (a plain HTTP 401 pre-upgrade is invisible to the WebSocket API). Treat it
      // as auth failure: stop reconnecting and surface it so the app can re-pair.
      if (ev.code === 4401) {
        this.manualClose = true;
        this._state.set('disconnected');
        this._authError.set(this.url);
        return;
      }
      this.scheduleReconnect();
    };
  }

  private dispatch(data: unknown): void {
    if (data instanceof ArrayBuffer) {
      for (const fn of this.binaryListeners) fn(data);
      return;
    }
    if (typeof data !== 'string') return;
    let event: ServerEvent;
    try {
      event = JSON.parse(data) as ServerEvent;
    } catch {
      return; // malformed frame — ignore, never throw
    }
    for (const fn of this.listeners) fn(event);
  }

  private scheduleReconnect(): void {
    this._state.set('reconnecting');
    const backoff = Math.min(BACKOFF_CAP_MS, BACKOFF_BASE_MS * 2 ** this.attempt);
    const jitter = Math.random() * backoff * 0.3;
    this.attempt++;
    this.clearTimer();
    this.reconnectTimer = setTimeout(() => this.open(), backoff + jitter);
  }

  private clearTimer(): void {
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
  }
}
