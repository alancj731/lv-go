import readline from 'node:readline/promises';
import { Writable } from 'node:stream';

import { createClient } from '@supabase/supabase-js';

const argumentsWithoutSeparator = process.argv.slice(2).filter((argument) => argument !== '--');
if (argumentsWithoutSeparator.length !== 1) {
  throw new Error('usage: pnpm admin:password -- user@example.com');
}

const email = argumentsWithoutSeparator[0].trim().toLowerCase();
if (!email || !email.includes('@')) {
  throw new Error('Enter a valid user email address.');
}

if (!process.stdin.isTTY || !process.stdout.isTTY) {
  throw new Error('An interactive terminal is required to enter the new password securely.');
}

const url =
  process.env.SUPABASE_URL ||
  (process.env.SUPABASE_PROJECT_REF
    ? `https://${process.env.SUPABASE_PROJECT_REF}.supabase.co`
    : '');
const secret = process.env.SUPABASE_SECRET_KEY || process.env.SUPABASE_SERVICE_ROLE_KEY;
if (!url || !secret) {
  throw new Error(
    'SUPABASE_PROJECT_REF (or SUPABASE_URL) and SUPABASE_SECRET_KEY (or SUPABASE_SERVICE_ROLE_KEY) are required',
  );
}

const supabase = createClient(url, secret, {
  auth: { autoRefreshToken: false, persistSession: false },
});

let target;
for (let page = 1; page <= 100 && !target; page += 1) {
  const { data, error } = await supabase.auth.admin.listUsers({ page, perPage: 100 });
  if (error) throw error;
  target = data.users.find((user) => user.email?.toLowerCase() === email);
  if (data.users.length < 100) break;
}
if (!target) throw new Error(`Supabase user not found: ${email}`);

let hidePromptOutput = true;
const hiddenOutput = new Writable({
  write(_chunk, _encoding, callback) {
    if (!hidePromptOutput) process.stdout.write(_chunk, _encoding);
    callback();
  },
});
const prompt = readline.createInterface({
  input: process.stdin,
  output: hiddenOutput,
  terminal: true,
});

let password;
try {
  process.stdout.write('New password: ');
  password = await prompt.question('');
  process.stdout.write('\nConfirm new password: ');
  const confirmation = await prompt.question('');
  process.stdout.write('\n');

  if (password !== confirmation) throw new Error('The passwords do not match.');
  if (password.length < 8) throw new Error('The password must be at least 8 characters long.');
} finally {
  hidePromptOutput = false;
  prompt.close();
}

const { error } = await supabase.auth.admin.updateUserById(target.id, { password });
if (error) throw error;

console.log(`Password changed for ${email}. Existing sessions may remain active until they expire.`);
