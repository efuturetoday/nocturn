import type { Device } from '../../core/protocol/nocturn-protocol';
import { relativeTime } from '../../shared/time/words';

export { relativeTime };

/** The three-letter kind column of a device row (`web`, `cli`, `rmt`), as the mock draws it. */
export function deviceKey(d: Device): string {
  switch (d.class) {
    case 'web':
      return 'web';
    case 'tool':
      return 'cli';
    case 'agent':
      return 'rmt';
    case 'appliance':
      return 'box';
    default:
      return 'app';
  }
}

/** What a device is, in words. */
export function deviceKind(d: Device): string {
  switch (d.class) {
    case 'web':
      return 'Browser';
    case 'tool':
      return 'Command line';
    case 'agent':
      return 'Remote agent';
    case 'appliance':
      return 'Appliance';
    default:
      return 'App';
  }
}

/**
 * Whether the device can answer an approval. The daemon never puts a capability on the wire (a
 * value the client controls is not a fact about the client), so this is the rule by class: a remote
 * agent asks, it is not asked.
 */
export function deviceApproves(d: Device): boolean {
  return d.class !== 'agent';
}

/** The sentence form: "active now", "2 h ago". */
export function lastSeen(iso: string | undefined, now: number): string {
  const r = relativeTime(iso, now);
  if (r === 'never') return 'Never connected';
  return r === 'now' ? 'Active now' : `Last seen ${r} ago`;
}

/** The detail line of a device row: what it is and whether it can answer an approval. */
export function deviceSub(d: Device): string {
  return `${deviceKind(d)} · ${deviceApproves(d) ? 'approves' : 'cannot approve'}`;
}
