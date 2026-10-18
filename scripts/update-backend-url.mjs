import { spawnSync } from 'node:child_process';
import { spawnSync } from 'node:child_process';
import { readFile, writeFile } from 'node:fs/promises';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const repositoryRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const envPath = resolve(repositoryRoot, '.env');
const livekitAgentPath = resolve(repositoryRoot, 'livekit-agent-ts');
const livekitAgentPath = resolve(repositoryRoot, 'livekit-agent-ts');
const backendURL = process.argv[2]?.trim();

function runLiveKitAgentCommand(args, description) {
  console.log(`${description}...`);

  const result = spawnSync('lk', ['agent', ...args], {
    cwd: livekitAgentPath,
    stdio: 'inherit',
  });

  if (result.error) {
    if (result.error.code === 'ENOENT') {
      console.error('LiveKit CLI (lk) was not found. Install it and authenticate with LiveKit Cloud.');
    } else {
      console.error(`Unable to run LiveKit CLI: ${result.error.message}`);
    }
    process.exit(1);
  }

  if (result.status !== 0) {
    console.error(`${description} failed.`);
    process.exit(result.status ?? 1);
  }
}

function runLiveKitAgentCommand(args, description) {
  console.log(`${description}...`);

  const result = spawnSync('lk', ['agent', ...args], {
    cwd: livekitAgentPath,
    stdio: 'inherit',
  });

  if (result.error) {
    if (result.error.code === 'ENOENT') {
      console.error('LiveKit CLI (lk) was not found. Install it and authenticate with LiveKit Cloud.');
    } else {
      console.error(`Unable to run LiveKit CLI: ${result.error.message}`);
    }
    process.exit(1);
  }

  if (result.status !== 0) {
    console.error(`${description} failed.`);
    process.exit(result.status ?? 1);
  }
}

if (!backendURL || process.argv.length !== 3) {
  console.error('Usage: pnpm backend:url <backend-api-url>');
  process.exit(1);
}

let parsedURL;
try {
  parsedURL = new URL(backendURL);
} catch {
  console.error('BACKEND_API_URL must be a valid URL.');
  process.exit(1);
}

if (!['http:', 'https:'].includes(parsedURL.protocol)) {
  console.error('BACKEND_API_URL must use http:// or https://.');
  process.exit(1);
}

let contents;
try {
  contents = await readFile(envPath, 'utf8');
} catch (error) {
  if (error.code === 'ENOENT') {
    console.error('Root .env file was not found. Create it before running this command.');
  } else {
    console.error(`Unable to read ${envPath}: ${error.message}`);
  }
  process.exit(1);
}

const assignment = `BACKEND_API_URL=${backendURL}`;
const lines = contents.split(/\r?\n/);
let found = false;

const updatedLines = lines.map((line) => {
  if (/^\s*(?:export\s+)?BACKEND_API_URL\s*=/.test(line)) {
    found = true;
    return assignment;
  }
  return line;
});

if (!found) {
  if (updatedLines.length > 0 && updatedLines.at(-1) !== '') updatedLines.push('');
  updatedLines.push(assignment);
}

await writeFile(envPath, updatedLines.join('\n'), 'utf8');
console.log('Updated BACKEND_API_URL in .env.');

runLiveKitAgentCommand(
  ['update-secrets', '--secrets', `BACKEND_API_URL=${backendURL}`],
  'Updating BACKEND_API_URL for the LiveKit Cloud agent',
);
runLiveKitAgentCommand(['deploy'], 'Rebuilding and deploying the LiveKit Cloud agent');

console.log('Updated and redeployed the LiveKit Cloud agent.');
