// Builds the worker and the installer for one Windows architecture: node scripts/build.mjs x64|x86|arm64
import { execSync } from 'node:child_process';

const targets = {
  x64: ['amd64', 'x86_64-pc-windows-msvc'],
  x86: ['386', 'i686-pc-windows-msvc'],
  arm64: ['arm64', 'aarch64-pc-windows-msvc'],
};
const arch = process.argv[2] ?? 'x64';
if (!targets[arch]) throw new Error(`Unknown architecture ${arch}. Use x64, x86 or arm64.`);
const [goarch, triple] = targets[arch];

const run = (cmd, env = {}) => execSync(cmd, { stdio: 'inherit', env: { ...process.env, ...env } });
run(`go build -C worker -o ../src-tauri/binaries/notibai-worker-${triple}.exe .`, { GOOS: 'windows', GOARCH: goarch, CGO_ENABLED: '0' });
run(`npx tauri build --target ${triple}`);
