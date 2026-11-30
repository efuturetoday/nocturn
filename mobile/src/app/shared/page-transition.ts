import { createAnimation, type AnimationBuilder } from '@ionic/angular/standalone';

/**
 * The push and back transition between pages: iOS's push, made of whole pages.
 *
 * Ionic's own iOS transition moves a page's parts (its `ion-content`, the toolbars of an `ion-header`
 * that is a direct child, a footer) and leaves the page itself standing; it relies on the page being
 * transparent so the one underneath shows where no part covers it. Our pages are not built that way:
 * `n-page-header` renders its `ion-header` inside a host that is `display: contents` and carries the
 * status strip, and every routed page owns its background (4-ionic-parts.css, "Layering"). Moving
 * parts would leave the header standing while the content slides, and an opaque page that stands
 * still would cover the page it is meant to slide over from the first frame.
 *
 * So the page is the unit: header, strip, content and composer move as one box, and its background
 * covers what it passes. The keyframes, duration and easing are Ionic's (ios.transition): forward,
 * the entering page comes from the right and the leaving one drifts left and dims; back, the reverse.
 * The edge swipe drives the same animation through its progress.
 */
const DURATION = 540;
const EASING = 'cubic-bezier(0.32,0.72,0,1)';
const OFF_OPACITY = 0.8;

export const pageTransition: AnimationBuilder = (navEl, opts) => {
  const back = opts.direction === 'back';
  const rtl = navEl.ownerDocument.dir === 'rtl';
  const offRight = rtl ? '-99.5%' : '99.5%';
  const offLeft = rtl ? '33%' : '-33%';
  const gone = rtl ? '-100%' : '100%';

  const root = createAnimation()
    .duration(opts.duration ?? DURATION)
    .easing(opts.easing ?? EASING)
    .fill('both');

  const entering = createAnimation().addElement(opts.enteringEl).beforeRemoveClass('ion-page-invisible');
  if (back) entering.fromTo('transform', `translateX(${offLeft})`, 'translateX(0%)').fromTo('opacity', OFF_OPACITY, 1);
  else entering.fromTo('transform', `translateX(${offRight})`, 'translateX(0%)');
  root.addAnimation(entering);

  if (opts.leavingEl) {
    const leaving = createAnimation().addElement(opts.leavingEl);
    if (back) leaving.fromTo('transform', 'translateX(0%)', `translateX(${gone})`);
    else leaving.fromTo('transform', 'translateX(0%)', `translateX(${offLeft})`).fromTo('opacity', 1, OFF_OPACITY);
    root.addAnimation(leaving);
  }
  return root;
};
