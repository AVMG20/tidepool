// Copies the built client into public/sdk so every Tidepool install serves it
// at /sdk/tidepool.js (with tidepool.d.ts beside it).
import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const pkg = join(dirname(fileURLToPath(import.meta.url)), '..');
const out = join(pkg, '..', '..', 'public', 'sdk');
const { version } = JSON.parse(readFileSync(join(pkg, 'package.json'), 'utf8'));

mkdirSync(out, { recursive: true });
const banner = `/*! @tidepool/js v${version} | MIT | import { createClient } from '/sdk/tidepool.js' */\n`;
writeFileSync(join(out, 'tidepool.js'), banner + readFileSync(join(pkg, 'dist', 'index.js'), 'utf8'));
copyFileSync(join(pkg, 'dist', 'index.d.ts'), join(out, 'tidepool.d.ts'));
console.log(`@tidepool/js v${version} → public/sdk/tidepool.js, public/sdk/tidepool.d.ts`);
