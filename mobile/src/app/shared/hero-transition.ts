import { createAnimation, type Animation, type AnimationBuilder } from '@ionic/angular/standalone';

/**
 * The hero → chat transition: a CAMERA PAN DOWNWARD.
 *
 * Nothing here slides over anything. The camera tilts down, so the hero's wordmark, its input and
 * the menu button rise out of frame, and below them, coming into frame from underneath, is the
 * conversation.
 *
 * The one rule that makes it a camera rather than a card: THE CHAT PAGE TRAVELS AT EXACTLY THE SPEED
 * OF THE NEAR PLANE, on exactly the same curve. It sits at the same depth as the input, so it has to
 * move like it. Give it its own timing — a different easing, a head start, a stagger of its header
 * and composer — and the eye immediately reads two layers: a page arriving on top of another page.
 * Locked to the near plane it reads as the next thing further down on the same page.
 *
 * For the same reason nothing fades. A camera does not dissolve what it pans away from; things leave
 * the frame. The rising page is opaque and covers what it passes by itself.
 *
 * One curve for everything, so the whole frame accelerates and settles together, the way a real
 * camera move does. Single-segment keyframes throughout, which is also why the easing can sit on the
 * animations here: an easing only re-times keyframe offsets when there are intermediate offsets to
 * re-time, and there are none.
 *
 * It is a ROUTE transition, not a single page that morphs. The hero and the chat stay separate
 * components with separate lifecycles; this only replaces the animation Ionic would otherwise play
 * between them, so the routing, the back stack and both components are untouched. A plane the hero
 * does not have (or a hero that is not there at all) is skipped, never an error.
 *
 * Passed per navigation (NavController.navigateForward({ animation })), never registered globally:
 * every other route keeps Ionic's platform-correct default.
 */
const DURATION = 780;
/** The camera's own curve: it takes a moment to get moving and settles rather than stopping. */
const CAMERA = 'cubic-bezier(0.45, 0, 0.15, 1)';

/**
 * The hero's planes, nearest first, with how far each travels as a fraction of the camera's throw.
 * 1 is the near plane — the input, and the chat page arriving from below. The wordmark is a hair
 * behind it, so the lockup opens up slightly as it leaves instead of moving as one stamped block.
 */
const PLANES: ReadonlyArray<readonly [selector: string, depth: number]> = [
  ['.ask', 1],
  ['.burger', 1],
  ['.brand', 0.9],
];

/** Whether the reader has asked for less movement. Read per transition, not cached — it can change. */
function reducedMotion(): boolean {
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}

/**
 * One camera move, in either direction.
 *
 * `down` is hero → chat: the world rises out of frame and the conversation comes up from below.
 * `up` is the way back: the conversation drops out of frame and the world settles back down into it.
 * The two are the same move played against a sign, which is the point — leaving a chat should undo
 * the gesture that opened it, not play a different animation that happens to end in the same place.
 */
function cameraMove(
  direction: 'down' | 'up',
  enteringEl: HTMLElement,
  leavingEl: HTMLElement | undefined,
  hero: HTMLElement | undefined,
  chat: HTMLElement | undefined,
): Animation {
  const root = createAnimation(`camera-${direction}`).easing(CAMERA).duration(DURATION).addElement(enteringEl);

  // Reduced motion still needs the entering page made visible — Ionic leaves it hidden until an
  // animation touches it — but nothing has to travel to get there.
  if (reducedMotion()) {
    return root.duration(0).beforeRemoveClass('ion-page-invisible').fromTo('opacity', '1', '1');
  }

  // The camera's throw, in pixels: one screenful.
  //
  // Pixels, not percentages. A percentage translateY resolves against the ELEMENT'S OWN height, so
  // the same `-100%` moves the chat page by a screenful and the input by its own 52px.
  // The near plane has to travel exactly as far as the chat page or the two are not welded, and
  // depth only means anything if every plane measures its share of the SAME distance.
  const throwPx = (leavingEl ?? enteringEl).getBoundingClientRect().height;
  const sign = direction === 'down' ? -1 : 1;

  // The chat page is the near plane's other half: off-frame below when the camera is up at the
  // hero, in frame when it has panned down.
  //
  // beforeRemoveClass is load-bearing. Ionic parks the entering page at ion-page-invisible
  // (opacity: 0) and only lifts it when the transition finishes. Its own transitions animate
  // opacity, so they never notice; this one animates transform only, so without it the page travels
  // the whole way invisible and snaps in at the end — the animation runs perfectly and looks like no
  // animation at all.
  const parts: Animation[] = [createAnimation().addElement(enteringEl).beforeRemoveClass('ion-page-invisible')];

  // Guarded like the hero below it. Ionic omits leavingEl when there is nothing to leave — a cold
  // start straight onto a route, or a replaced history entry — and substituting the entering page
  // for the missing one would translate the arriving hero off the bottom of the screen as if it were
  // the chat.
  if (chat) {
    parts.push(
      createAnimation()
        .addElement(chat)
        .fromTo(
          'transform',
          direction === 'down' ? `translateY(${throwPx}px)` : 'translateY(0)',
          direction === 'down' ? 'translateY(0)' : `translateY(${throwPx}px)`,
        ),
    );
  }

  if (hero) {
    for (const [selector, depth] of PLANES) {
      const el = hero.querySelector(selector);
      if (!el) continue;
      const away = `translateY(${Math.round(sign * throwPx * depth)}px)`;
      parts.push(
        createAnimation()
          .addElement(el)
          .fromTo(
            'transform',
            direction === 'down' ? 'translateY(0)' : away,
            direction === 'down' ? away : 'translateY(0)',
          ),
      );
    }
  }

  return root.addAnimation(parts);
}

/** Hero → chat: the camera pans down. */
export const heroToChat: AnimationBuilder = (_baseEl: HTMLElement, opts: unknown): Animation => {
  const { enteringEl, leavingEl } = opts as { enteringEl: HTMLElement; leavingEl?: HTMLElement };
  return cameraMove('down', enteringEl, leavingEl, leavingEl, enteringEl);
};

/** Chat → hero: the same move, reversed. The camera pans back up to the hero. */
export const chatToHero: AnimationBuilder = (_baseEl: HTMLElement, opts: unknown): Animation => {
  const { enteringEl, leavingEl } = opts as { enteringEl: HTMLElement; leavingEl?: HTMLElement };
  return cameraMove('up', enteringEl, leavingEl, enteringEl, leavingEl);
};
