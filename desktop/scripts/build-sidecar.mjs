// Build the Go engine as a Tauri sidecar with the target-triple suffix Tauri
// expects. Called by the Tauri before-dev/before-build hooks in package.json.
import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const desktopDir = path.resolve(scriptDir, '..');
const repoRoot = path.resolve(desktopDir, '..');
const { version } = JSON.parse(fs.readFileSync(path.join(desktopDir, 'package.json'), 'utf8'));
const binariesDir = path.join(desktopDir, 'src-tauri', 'binaries');

function run(command, args, options = {}) {
  return spawnSync(command, args, { encoding: 'utf8', ...options });
}

function targetTriple() {
  if (process.env.TAURI_ENV_TARGET_TRIPLE) return process.env.TAURI_ENV_TARGET_TRIPLE.trim();
  const direct = run('rustc', ['--print', 'host-tuple']);
  if (direct.status === 0 && direct.stdout.trim()) return direct.stdout.trim();
  const verbose = run('rustc', ['-vV']);
  if (verbose.status === 0) {
    const host = verbose.stdout.split('\n').find((line) => line.startsWith('host: '));
    if (host) return host.slice('host: '.length).trim();
  }
  throw new Error('Could not determine the Rust host target triple.');
}

const triple = targetTriple();
const goos = triple.includes('windows')
  ? 'windows'
  : triple.includes('apple-darwin')
    ? 'darwin'
    : triple.includes('linux')
      ? 'linux'
      : null;
const goarch = triple.startsWith('aarch64')
  ? 'arm64'
  : triple.startsWith('x86_64')
    ? 'amd64'
    : null;
if (!goos || !goarch) {
  throw new Error(`Unsupported sidecar target triple: ${triple}`);
}

const extension = triple.includes('windows') ? '.exe' : '';
const output = path.join(binariesDir, `skillsend-${triple}${extension}`);
fs.mkdirSync(binariesDir, { recursive: true });

console.log(`[skillsend] building Go sidecar for ${triple} -> ${path.relative(desktopDir, output)}`);
const result = run(
  'go',
  ['build', '-trimpath', '-ldflags', `-s -w -X main.version=${version}`, '-o', output, '.'],
  {
    cwd: repoRoot,
    stdio: 'inherit',
    env: { ...process.env, CGO_ENABLED: '0', GOOS: goos, GOARCH: goarch },
  },
);
if (result.status !== 0) process.exit(result.status ?? 1);
if (!triple.includes('windows')) fs.chmodSync(output, 0o755);
console.log(`[skillsend] sidecar ready: ${output}`);
