/**
 * A page the app did not write (a chat's html block, a widget's view), and the frame it is shown in
 * (ADR-33). It may have been written by a prompt injection, so it is treated as hostile: it runs in an iframe
 * whose sandbox gives it scripts and nothing else, under a policy that lets it load nothing at all.
 *
 * - `sandbox="allow-scripts"` and no other token, and only once the person asked for it to run
 *   (`PREVIEW_SANDBOX` until then: no token, no script): the page has an opaque origin (no
 *   allow-same-origin), so it cannot reach the app's DOM, storage, cookies, bearer or the daemon; it
 *   cannot submit a form, open a window, show a dialog, download, or navigate the app.
 * - `FRAME_CSP`, a `<meta>` put in front of everything the page wrote: no fetch, no image, font or
 *   media from the network, no worker, no `<base>`. Only inline script and style run. Its
 *   `frame-src 'none'` and `child-src 'none'` stop a frame with a URL (http, data:, blob:), not one
 *   made from `srcdoc` or left at about:blank: in Chrome and WebKit those load whatever the policy.
 * - `GUARD`, a script that runs before any of the page's: what a content security policy does not
 *   cover. WebRTC reaches any host whatever the policy says (a STUN request carries what the page
 *   puts in its host name), so its constructors are taken away; a frame inside the page would be a
 *   window with them back, so no frame may exist; and DNS prefetching is switched off.
 * - Declarative shadow roots are taken out of the page's markup (`withoutShadowRoots`): a shadow
 *   root is a tree the guard could not see into.
 * - The frame navigating itself away (a link, `location = …`, a meta refresh) is stopped by the
 *   app's own policy, `frame-src 'none'` in index.html, which governs every navigation of a frame
 *   the app holds.
 * - It tells the app its height by postMessage, and nothing else is read from it; the height is
 *   clamped (`clampHeight`).
 *
 * `frame.spec.ts` pins the document and runs the guard. Each line was found needed by a page that got
 * out without it, in Chrome and in WebKit (ADR-33).
 */

/** The sandbox tokens of a page that runs. One, on purpose. */
export const FRAME_SANDBOX = 'allow-scripts';

/** The sandbox tokens of a page before it was asked to run: none, so no script of it runs. */
export const PREVIEW_SANDBOX = '';

/** The policy the page runs under: nothing but its own inline script and style. */
export const FRAME_CSP = [
  "default-src 'none'",
  "script-src 'unsafe-inline'",
  "style-src 'unsafe-inline'",
  'img-src data: blob:',
  'font-src data:',
  'media-src data: blob:',
  "connect-src 'none'",
  "frame-src 'none'",
  "child-src 'none'",
  "worker-src 'none'",
  "object-src 'none'",
  "form-action 'none'",
  "base-uri 'none'",
].join('; ');

/** The message the page's height comes in. */
export const HEIGHT_MESSAGE = 'nocturn.frame.height';

/** How tall a page may draw itself inline; full screen gives it the screen. */
export const MIN_HEIGHT = 120;
export const MAX_INLINE_HEIGHT = 560;
/** How tall a page is drawn inline while its scripts do not run: it cannot say its height then. */
export const PREVIEW_HEIGHT = 240;

/** The colours and fonts the page is handed, so a page can look like the app it sits in. */
export interface FrameTheme {
  dark: boolean;
  bg: string;
  fg: string;
  muted: string;
  line: string;
  sans: string;
  mono: string;
  /** The app's @font-face rules with their files inline (fonts.ts), or none. */
  fonts?: string;
}

/** What the guard removes wherever the page puts it: every element that holds a document of its own. */
export const FRAME_ELEMENTS = 'iframe,frame,frameset,object,embed,portal,fencedframe';

/**
 * Runs first, in the page's own window. Each line closes a way out that the policy leaves open:
 * - the WebRTC constructors, made unwritable so the page cannot put them back;
 * - no shadow root can be made: `attachShadow`, and every parser that makes one from markup
 *   (`setHTMLUnsafe`, `setHTML`, `Document.parseHTMLUnsafe`, `Document.parseHTML`) and writing into
 *   the document's own parser (`document.open`, `write`, `writeln`), throw and cannot be put back.
 *   The rest of the page is one tree, which the observer sees whole;
 * - every frame, object or embed in the document is removed before it loads, however it got there
 *   (markup, script, a cloned template, a prefixed name): on every change to the tree, the whole
 *   document is searched, by functions taken before the page ran, so a page that replaces
 *   `Element.prototype.remove`, `querySelectorAll` or a `MutationRecord` getter changes nothing. A
 *   frame's document (about:srcdoc) commits a task later; the observer runs first, as a microtask;
 * - the observer watches the document itself, so replacing the root element does not escape it.
 */
export const GUARD = `(function(){"use strict";
var w=window,d=document,O=Object,apply=Reflect.apply,define=O.defineProperty;
function lock(o,k,v){if(o)try{define(o,k,{value:v,writable:false,configurable:false})}catch(e){}}
function refuse(){throw new TypeError("not in this page")}
["RTCPeerConnection","webkitRTCPeerConnection","mozRTCPeerConnection","RTCDataChannel","RTCRtpSender",
"RTCRtpReceiver","RTCRtpTransceiver","RTCIceCandidate","RTCSessionDescription","RTCDtlsTransport",
"RTCIceTransport","RTCSctpTransport","RTCCertificate","RTCEncodedAudioFrame","RTCEncodedVideoFrame"]
.forEach(function(k){lock(w,k,undefined)});
var E=w.Element&&w.Element.prototype,S=w.ShadowRoot&&w.ShadowRoot.prototype,D=w.Document;
lock(E,"attachShadow",refuse);
[E,S].forEach(function(p){lock(p,"setHTMLUnsafe",refuse);lock(p,"setHTML",refuse)});
lock(D,"parseHTMLUnsafe",refuse);lock(D,"parseHTML",refuse);
[D&&D.prototype,w.HTMLDocument&&w.HTMLDocument.prototype].forEach(function(p){
["open","write","writeln"].forEach(function(k){lock(p,k,refuse)})});
var all=D.prototype.querySelectorAll,remove=E.remove,item=w.NodeList.prototype.item,
count=O.getOwnPropertyDescriptor(w.NodeList.prototype,"length").get;
function sweep(){var q=apply(all,d,["${FRAME_ELEMENTS}"]);
for(var i=apply(count,q,[])-1;i>=0;i--)apply(remove,apply(item,q,[i]),[])}
new MutationObserver(sweep).observe(d,{childList:true,subtree:true})})();`;

/**
 * Posts the document's height to the app whenever it changes. The page may replace or forge it: it
 * can only ever ask for a height, and the app clamps it.
 */
export const REPORTER =
  '(function(){var last=-1;function send(){var h=Math.ceil(document.documentElement.scrollHeight);' +
  `if(h!==last){last=h;parent.postMessage({type:"${HEIGHT_MESSAGE}",height:h},"*")}}` +
  'addEventListener("load",send);addEventListener("resize",send);' +
  'if(typeof ResizeObserver==="function"){new ResizeObserver(send).observe(document.documentElement)}' +
  'setTimeout(send,0)})();';

/**
 * The document the frame is given: a doctype (the page's own, later, is ignored, so the page is never
 * in quirks mode), the policy, no DNS prefetching, the guard, then the app's fonts (data URLs), the
 * theme as CSS variables
 * (`--bg`, `--fg`, `--muted`, `--line`, `--font`, `--mono`) and a quiet default style the page may
 * override, the height reporter, and the page as the model wrote it, without its declarative shadow
 * roots. The parser puts everything before the page's own `<html>` into the head, so all of it is in
 * force before a byte of the page is read.
 */
export function framePage(html: string, theme: FrameTheme): string {
  const scheme = theme.dark ? 'dark' : 'light';
  const vars =
    `--bg:${cssValue(theme.bg)};--fg:${cssValue(theme.fg)};--muted:${cssValue(theme.muted)};` +
    `--line:${cssValue(theme.line)};--font:${cssValue(theme.sans)};--mono:${cssValue(theme.mono)}`;
  return (
    '<!doctype html>' +
    `<meta http-equiv="Content-Security-Policy" content="${FRAME_CSP}">` +
    '<meta http-equiv="x-dns-prefetch-control" content="off">' +
    '<meta charset="utf-8">' +
    `<script>${GUARD}</script>` +
    `<meta name="color-scheme" content="${scheme}">` +
    `<style>${fontFaces(theme.fonts ?? '')}:root{${vars};color-scheme:${scheme}}` +
    'html{background:var(--bg);color:var(--fg);font:15px/1.45 var(--font)}body{margin:12px}</style>' +
    `<script>${REPORTER}</script>` +
    withoutShadowRoots(html)
  );
}

/**
 * The page with no declarative shadow root left in it: every `shadowroot…` (the `shadowrootmode`
 * of a `<template>`, the older `shadowroot`, and their `shadowrootclonable` and the like) becomes
 * `shadowr00t…`, in any case, wherever it stands. An attribute name holds no character reference
 * and the page cannot write into the parser (`GUARD`), so the parser meets no such attribute: the
 * template stays an inert template. In the page's script the same word becomes a property nobody
 * has (`el.shadowR00t`), which is what `shadowRoot` would be here anyway, with `attachShadow` gone.
 */
export function withoutShadowRoots(html: string): string {
  return html.replace(/shadowroot/gi, (m) => m.slice(0, 7) + '00' + m.slice(9));
}

/** The font faces as they may stand inside the `<style>`: nothing that ends the tag. */
function fontFaces(css: string): string {
  return css.replace(/</g, '');
}

/** A theme value as it may stand inside the `<style>`: nothing that ends the declaration or the tag. */
function cssValue(v: string): string {
  return v.replace(/[;{}<>"\\]/g, '').trim();
}

/**
 * The height a frame takes for a message it received, or null when the message is not one. `max` is
 * the inline ceiling, or the screen in full screen.
 */
export function clampHeight(data: unknown, max: number): number | null {
  if (!data || typeof data !== 'object') return null;
  const m = data as { type?: unknown; height?: unknown };
  if (m.type !== HEIGHT_MESSAGE || typeof m.height !== 'number' || !Number.isFinite(m.height)) return null;
  return Math.round(Math.min(Math.max(m.height, MIN_HEIGHT), Math.max(max, MIN_HEIGHT)));
}
