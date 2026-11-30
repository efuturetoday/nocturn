// The Instrument style's one rule, enforced in CI (npm run lint:styles):
// component and global styles read --n-* tokens only — no colour literals, no --ion-color-*, no
// --p-* primitives. Layers 1 to 3 of the theme are where literals and Ionic's variables live.
// Spec: .agents/docs/app-design/a-spec.md, "Lint rule (CI)".

/** Ionic's documented component custom properties a style may SET (it reads only --n-*). */
const IONIC_PROPS = [
  'background',
  'color',
  'border',
  'padding',
  'inner',
  'min',
  'max',
  'width',
  'height',
  'indicator',
  'handle',
  'track',
  'ripple',
  'box',
  'placeholder',
  'highlight',
  'icon',
  'button',
  'backdrop',
  'offset',
  'spinner',
  'progress',
  'bar',
  'knob',
  'pin',
  'margin',
  'transition',
  'checkmark',
  'clear',
  'cancel',
  'detail',
  'separator',
  'side',
];

export default {
  rules: {
    'color-no-hex': true,
    'color-named': 'never',
    'function-disallowed-list': [
      'rgb',
      'rgba',
      'hsl',
      'hsla',
      'hwb',
      'lab',
      'lch',
      'oklab',
      'oklch',
      'color',
      'color-mix',
    ],
    // Values may only reference our semantic or component tokens; and no text is set smaller than
    // 11px (Apple's caption 2, Material's label small), so a literal size under it is refused.
    'declaration-property-value-disallowed-list': {
      '/.*/': ['/var\\(\\s*--(?!n-)/'],
      '/^font(-size)?$/': ['/(^|\\s)([0-9]|10)(\\.[0-9]+)?px/'],
    },
    // Components declare only --n-<component>-* tokens, or set Ionic's documented component props.
    'custom-property-pattern': [
      `^(n-[a-z0-9]+(-[a-z0-9]+)*|(${IONIC_PROPS.join('|')})(-[a-z]+)*)$`,
      { severity: 'error' },
    ],
    // Layers come from the layer tokens (2-semantic.css: base, header, sheet, toast), never a number.
    'declaration-property-value-allowed-list': {
      'z-index': ['/^var\\(--n-layer-(base|header|sheet|toast)\\)$/'],
    },
    // Breakpoints are Ionic's: no width media query (scripts/no-width-media.mjs says why).
    'media-feature-name-disallowed-list': ['width', 'min-width', 'max-width'],
  },
  overrides: [
    { files: ['**/*.scss'], customSyntax: 'postcss-scss' },
    {
      files: ['src/theme/[123]-*.css'],
      rules: {
        'color-no-hex': null,
        'function-disallowed-list': null,
        'declaration-property-value-disallowed-list': null,
        'custom-property-pattern': null,
      },
    },
  ],
};
