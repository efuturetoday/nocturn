// The app styles itself with its own tokens and a small component set (a-spec.md): no Tailwind and
// no daisyUI. Fails when either appears among package.json's dependencies.
import { readFileSync } from 'node:fs';

const pkg = JSON.parse(readFileSync(new URL('../package.json', import.meta.url), 'utf8'));
const deps = Object.keys({ ...pkg.dependencies, ...pkg.devDependencies, ...pkg.peerDependencies });
const banned = deps.filter((d) => /^(tailwindcss|daisyui|@tailwindcss\/.*)$/.test(d));
if (banned.length) {
  console.error(`package.json must not depend on ${banned.join(', ')} (.agents/docs/app-design/a-spec.md)`);
  process.exit(1);
}
