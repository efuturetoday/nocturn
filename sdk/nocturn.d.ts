// Ambient type declarations for the Nocturn guest runtime.
//
// A plugin (or a code_run script) runs on an embedded QuickJS interpreter with a
// small prepended runtime (internal/script/prelude.js). This file describes what
// that runtime exposes so you get autocomplete and type-checking — with a
// bundler + .ts OR just `// @ts-check` + JSDoc in plain .js (no build step).
//
// Point your tsconfig at it, e.g.:
//   { "compilerOptions": { "checkJs": true, "strict": true },
//     "include": ["plugin.js", "path/to/nocturn.d.ts"] }
//
// SECURITY MODEL: nothing here grants authority. Every outward-facing call
// (fetch, fs, the nocturn helpers) bottoms out at nocturn.call, which reaches only
// the built-in tools the plugin's manifest lists in "uses", each decided by the
// permission tree exactly as the model's own call would be. A denied effect throws.
//
// Tool names are the built-in tools' own: http_read, file_write, dns_resolve, …
// (docs/control/permissions/tools.md lists every tool with its arguments).

export {}; // make this a module-free ambient file

declare global {
  // ------------------------------------------------------------------ core gate

  /** The JSON envelope http_read and http_write return. */
  interface HttpResponseEnvelope {
    status: number;
    statusText: string;
    headers: Record<string, string>;
    /** The response body as text. */
    body: string;
  }

  interface FileStat {
    exists: boolean;
    isDir: boolean;
    size: number;
  }

  interface FileEntry {
    name: string;
    isDir: boolean;
    size: number;
  }

  /** A clean, promise-based filesystem confined to the workspace's mount, gated per call. */
  interface NocturnFs {
    readFile(path: string): Promise<string>;
    writeFile(path: string, data: string | Uint8Array): Promise<void>;
    list(path?: string): Promise<FileEntry[]>;
    stat(path: string): Promise<FileStat>;
    remove(path: string): Promise<void>;
    /** Paths matching a glob (e.g. "*.md"), under path or the mount's root. */
    search(pattern: string, path?: string): Promise<string[]>;
    move(from: string, to: string): Promise<void>;
  }

  interface PingResult {
    host: string;
    ip: string;
    ok: boolean;
    rtt_ms: number;
  }

  interface TimeNow {
    unix: number;
    iso: string;
    utc: string;
    timezone: string;
    offset_seconds: number;
  }

  interface Reminder {
    id: string;
    fireAt: string;
    message: string;
    title?: string;
  }

  interface Speaker {
    /** Empty when the speaker is not recognised, and always outside a spoken session. */
    name: string;
    confidence: number;
  }

  type DnsType = "A" | "AAAA" | "IP" | "MX" | "TXT" | "CNAME" | "NS" | "PTR" | "SRV";

  interface Nocturn {
    /**
     * The one host gate: call a built-in tool by its name with the arguments it takes.
     * Synchronous: returns the tool's result as a string, or throws (a denied or failed
     * effect becomes a thrown Error). Prefer fetch, fs and the helpers below; use call()
     * for a tool without one.
     */
    call(tool: "http_read", args: { url: string; method?: "GET" | "HEAD"; as?: string }): string;
    call(tool: "http_write", args: { url: string; method?: "POST" | "PUT" | "PATCH" | "DELETE"; body?: string; content_type?: string; as?: string }): string;
    call(tool: "file_read", args: { path: string }): string;
    call(tool: "file_write", args: { path: string; content: string }): string;
    call(tool: "file_list", args: { path?: string }): string;
    call(tool: "file_stat", args: { path: string }): string;
    call(tool: "file_remove", args: { path: string }): string;
    call(tool: "file_search", args: { pattern: string; path?: string }): string;
    call(tool: "file_move", args: { from: string; to: string }): string;
    call(tool: "dns_resolve", args: { host: string; type?: DnsType }): string;
    call(tool: "ping", args: { host: string }): string;
    call(tool: "time_now", args?: Record<string, never>): string;
    call(tool: "notify", args: { message: string; title?: string }): string;
    call(tool: "remind", args: { when: string; message: string; title?: string }): string;
    call(tool: "remind_list", args?: Record<string, never>): string;
    call(tool: "work_update", args: { id: string; status?: string; [field: string]: unknown }): string;
    call(tool: "wake", args: { seconds: number; note: string }): string;
    call(tool: "knowledge_search", args: { query: string; limit?: number }): string;
    call(tool: "whoami", args?: Record<string, never>): string;
    call(tool: "skill_read", args: { name: string; path: string }): string;
    call(tool: "memory_read", args: { path: string }): string;
    call(tool: "memory_write", args: { path: string; summary: string; content: string }): string;
    call(tool: string, args?: Record<string, unknown>): string;

    /** Purpose-built async filesystem (gated). */
    fs: NocturnFs;

    /** Reachability of a host (ping, gated on the host). */
    ping(host: string): PingResult;
    /** The daemon's clock (time_now). */
    now(): TimeNow;
    /** Tell the user now, on their devices (notify). */
    notify(message: string, title?: string): unknown;
    /**
     * A work item with a time, which pops then (remind). when: "in 2h", a local
     * "2026-12-01T09:00", or RFC 3339 with an offset.
     */
    remind(when: string, message: string, title?: string): unknown;
    /** The reminders still to come, soonest first (remind_list). */
    reminders(): Reminder[];
    /** Drop a reminder by its id (work_update to "dropped"). */
    cancelReminder(id: string): unknown;
    /** Resume this session after a delay, with note as the prompt (wake). */
    wake(seconds: number, note: string): unknown;
    /** The user's own documents (knowledge_search); present where an embedder is configured. */
    knowledge: {
      /** The passages that answer query, rendered with their file and section. */
      search(query: string, limit?: number): string;
    };
    /** Who is speaking, as recognised from their voice (whoami). */
    whoami(): Speaker;
    /** DNS records of a host (dns_resolve), A by default. */
    resolve(host: string, type?: DnsType): unknown;
    /** One of a skill's bundled files, as text (skill_read). */
    skillFile(skill: string, path: string): string;
    /** The assistant's own notes (memory_read, memory_write). */
    memory: {
      read(path: string): string;
      /** Replace a note whole; summary is the one line the memory catalog shows. */
      write(path: string, summary: string, content: string): string;
    };
  }

  const nocturn: Nocturn;

  // ------------------------------------------------------- plugin authoring contract

  type ToolResult = string | object | Promise<string | object>;

  /** What every call of a plugin's tool is handed beside its arguments. */
  interface PluginContext {
    /** The plugin's settings as the owner set them (plugin.json "settings"). */
    settings: Record<string, unknown>;
    /** The household profile fields the plugin declared and was granted (plugin.json "profile"). */
    profile: Record<string, unknown>;
  }

  interface NocturnPlugin {
    /**
     * Each tool by its name in plugin.json (the model sees it as <plugin>_<tool>):
     * `(args, ctx) => result`. A string result is returned as it is, anything else as
     * JSON; a thrown error fails the call with its message.
     */
    tools: Record<string, (args: any, ctx: PluginContext) => ToolResult>;
  }

  /** Assign your plugin here: `globalThis.plugin = { tools: { ... } }`. */
  var plugin: NocturnPlugin;

  // ----------------------------------------------------------- Web/Node polyfills

  const console: { log(...a: any[]): void; error(...a: any[]): void };
  function print(...a: any[]): void;

  /** Base64 over a binary string (throws on code points > 0xff). */
  function btoa(data: string): string;
  function atob(data: string): string;

  class TextEncoder {
    encode(input?: string): Uint8Array;
  }
  class TextDecoder {
    decode(input?: Uint8Array | ArrayBuffer): string;
  }

  class URLSearchParams {
    constructor(init?: string | Record<string, string> | URLSearchParams);
    append(name: string, value: string): void;
    set(name: string, value: string): void;
    get(name: string): string | null;
    getAll(name: string): string[];
    has(name: string): boolean;
    delete(name: string): void;
    forEach(cb: (value: string, key: string, parent: URLSearchParams) => void, thisArg?: any): void;
    toString(): string;
  }

  /** Pragmatic http(s) URL parser — NOT fully WHATWG-compliant. */
  class URL {
    constructor(url: string, base?: string);
    protocol: string;
    username: string;
    password: string;
    host: string;
    hostname: string;
    port: string;
    pathname: string;
    search: string;
    hash: string;
    origin: string;
    href: string;
    searchParams: URLSearchParams;
    toString(): string;
  }

  /** Minimal Buffer: utf8 / base64 / base64url / hex only. */
  interface NocturnBuffer extends Uint8Array {
    toString(encoding?: "utf8" | "base64" | "base64url" | "hex"): string;
  }
  const Buffer: {
    from(data: string | Uint8Array, encoding?: "utf8" | "base64" | "base64url" | "hex"): NocturnBuffer;
  };

  class Headers {
    constructor(init?: Record<string, string> | [string, string][] | Headers);
    get(name: string): string | null;
    set(name: string, value: string): void;
    append(name: string, value: string): void;
    has(name: string): boolean;
    delete(name: string): void;
    forEach(cb: (value: string, key: string, parent: Headers) => void, thisArg?: any): void;
  }

  class FormData {
    append(name: string, value: string | Uint8Array, filename?: string): void;
    set(name: string, value: string | Uint8Array, filename?: string): void;
    get(name: string): string | Uint8Array | null;
    getAll(name: string): (string | Uint8Array)[];
    has(name: string): boolean;
    delete(name: string): void;
    forEach(cb: (value: any, key: string, parent: FormData) => void, thisArg?: any): void;
  }

  class Response {
    readonly status: number;
    readonly statusText: string;
    readonly headers: Headers;
    readonly ok: boolean;
    text(): Promise<string>;
    json(): Promise<any>;
    arrayBuffer(): Promise<ArrayBuffer>;
  }

  interface RequestInit {
    method?: string;
    /** Content-Type is honored; other request headers are NOT forwarded (the host owns the credential channel). */
    headers?: Record<string, string> | Headers;
    body?: string | object | URLSearchParams | FormData | Uint8Array;
  }

  /**
   * fetch routes through the gate: GET/HEAD → http_read, others → http_write.
   * A denied or failed request rejects with the thrown error.
   */
  function fetch(url: string | URL, init?: RequestInit): Promise<Response>;

  // --------------------------------------------------------------- fs (node-ish)

  interface Dirent {
    name: string;
    isDirectory(): boolean;
    isFile(): boolean;
  }
  interface Stats {
    size: number;
    isDirectory(): boolean;
    isFile(): boolean;
  }

  /**
   * A node:fs-shaped shim over the gated file_* tools, confined to the workspace's mount.
   * Unsupported methods (mkdir, copy, append, streams, fds, watch) throw. Prefer nocturn.fs.
   */
  const fs: {
    readFileSync(path: string, encoding?: string): string;
    writeFileSync(path: string, data: string | Uint8Array): void;
    readdirSync(path?: string, opts?: { withFileTypes?: boolean }): string[] | Dirent[];
    statSync(path: string): Stats;
    existsSync(path: string): boolean;
    unlinkSync(path: string): void;
    rmSync(path: string, opts?: { recursive?: boolean }): void;
    renameSync(from: string, to: string): void;
    promises: {
      readFile(path: string): Promise<string>;
      writeFile(path: string, data: string | Uint8Array): Promise<void>;
      readdir(path?: string, opts?: { withFileTypes?: boolean }): Promise<string[] | Dirent[]>;
      stat(path: string): Promise<Stats>;
      unlink(path: string): Promise<void>;
      rm(path: string, opts?: { recursive?: boolean }): Promise<void>;
      rename(from: string, to: string): Promise<void>;
    };
  };

  /** Minimal CommonJS shim: 'fs' | 'fs/promises' | 'buffer' | 'util' (each also as 'node:…'). */
  function require(module: string): any;
}
