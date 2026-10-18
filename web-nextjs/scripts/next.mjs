import { spawn } from 'node:child_process';

const command = process.argv[2];
if (!['dev', 'build', 'start'].includes(command)) {
  throw new Error('expected one of: dev, build, start');
}

process.env.NEXT_PUBLIC_API_URL ||= process.env.BACKEND_API_URL || 'http://localhost:8080';
process.env.NEXT_PUBLIC_SUPABASE_URL ||=
  process.env.SUPABASE_URL ||
  (process.env.SUPABASE_PROJECT_REF
    ? `https://${process.env.SUPABASE_PROJECT_REF}.supabase.co`
    : '');
process.env.NEXT_PUBLIC_SUPABASE_ANON_KEY ||= process.env.SUPABASE_ANON_KEY || '';

if (!process.env.NEXT_PUBLIC_SUPABASE_URL || !process.env.NEXT_PUBLIC_SUPABASE_ANON_KEY) {
  throw new Error('Supabase public URL and anonymous key are required');
}

const nextBin = new URL('../node_modules/next/dist/bin/next', import.meta.url).pathname;
const child = spawn(process.execPath, [nextBin, command], {
  env: process.env,
  stdio: 'inherit',
});

child.on('exit', (code, signal) => {
  if (signal) process.kill(process.pid, signal);
  process.exit(code ?? 1);
});
