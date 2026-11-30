import { CapacitorConfig } from '@capacitor/cli';
import { KeyboardResize, KeyboardStyle } from '@capacitor/keyboard';

const config: CapacitorConfig = {
  appId: 'me.itexpert.nocturn',
  appName: 'Nocturn',
  webDir: 'dist/mobile/browser',
  plugins: {
    // resize: none. Not a preference — no mode can do what is needed here. The plugin applies every
    // one of native/body/ionic on a delay of the keyboard's animation duration PLUS 200ms, as an
    // unanimated write (Keyboard.m, setKeyboardHeight:delay:), so the composer always lands after the
    // keys have stopped. native additionally resizes the WebView, which changes what a vh is and
    // moves the start page's centred content; body and ionic shrink ion-app, which moves it too.
    // So: nothing resizes, and KeyboardService lifts the composer from keyboardWillShow.
    //
    // The keyboard follows the appearance the app is drawn in: the device's until ThemeService sets
    // Light or Dark explicitly once the owner chose one.
    Keyboard: { resize: KeyboardResize.None, style: KeyboardStyle.Default },
  },
  // `server.url` points the webview at a dev server instead of the bundled assets. Convenient on the
  // LAN, fatal in a shipped build — and invisible once committed, because `cap sync` bakes it into
  // ios/App/App/capacitor.config.json, which is gitignored. So it comes from the environment and is
  // absent by default: `CAP_SERVER_URL=http://192.168.x.x:4200 npx cap sync ios`.
  ...(process.env['CAP_SERVER_URL'] ? { server: { url: process.env['CAP_SERVER_URL'] } } : {}),
};

export default config;
