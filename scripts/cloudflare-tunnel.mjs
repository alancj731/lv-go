import { spawn } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const origin = process.argv[2]?.trim() || 'http://localhost:8080';

if (process.argv.length > 3) {
  console.error('Usage: node scripts/cloudflare-tunnel.mjs [origin-url]');
  process.exit(1);
}

let parsedOrigin;
try {
  parsedOrigin = new URL(origin);
} catch {
  console.error('Origin must be a valid URL.');
  process.exit(1);
}

if (!['http:', 'https:'].includes(parsedOrigin.protocol)) {
  console.error('Origin must use http:// or https://.');
  process.exit(1);
}

console.log(`Starting a Cloudflare quick tunnel to ${origin}`);

// Passing a minimal temporary config prevents cloudflared from loading the user's
// ~/.cloudflared/config.yml. An empty file is not sufficient: cloudflared reports it as invalid.
const configDirectory = mkdtempSync(join(tmpdir(), 'cloudflared-quick-tunnel-'));
const configPath = join(configDirectory, 'config.yml');
writeFileSync(configPath, '{}\n', 'utf8');

function removeTemporaryConfig() {
  rmSync(configDirectory, { recursive: true, force: true });
}

const tunnel = spawn(
  'cloudflared',
  ['tunnel', '--config', configPath, '--no-autoupdate', '--url', origin],
  { stdio: 'inherit' },
);

tunnel.on('error', (error) => {
  if (error.code === 'ENOENT') {
    console.error('cloudflared was not found. Install it before starting the tunnel.');
  } else {
    console.error(`Unable to start cloudflared: ${error.message}`);
  }
  removeTemporaryConfig();
  process.exitCode = 1;
});

tunnel.on('exit', (code, signal) => {
  removeTemporaryConfig();

  if (signal) {
    process.kill(process.pid, signal);
    return;
  }

  process.exitCode = code ?? 1;
});
