// Regenerate only the formats shipped by Skillberth from the desktop master.
import { run } from '@tauri-apps/cli';
import { copyFileSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const out = mkdtempSync(join(tmpdir(), 'skillberth-icons-'));
try {
  await run(['icon', 'app-icon.svg', '--output', out]);
  for (const file of ['32x32.png', '128x128.png', '128x128@2x.png', 'icon.icns', 'icon.ico']) {
    copyFileSync(join(out, file), join('src-tauri/icons', file));
  }
  copyFileSync(join(out, '128x128@2x.png'), '../docs/images/brand-icon.png');

  // Remove the transparent Dock margin for small marks inside the UI.
  const mark = readFileSync('app-icon.svg', 'utf8')
    .replace('viewBox="0 0 1024 1024"', 'viewBox="96 96 832 832"');
  for (const file of ['src/mark.svg', '../webui/assets/favicon.svg']) {
    writeFileSync(file, '<!-- Generated from desktop/app-icon.svg by npm run icons -->\n' + mark);
  }
} finally {
  rmSync(out, { recursive: true, force: true });
}
