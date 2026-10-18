import { createClient } from '@supabase/supabase-js';

const email = process.argv.slice(2).find((argument) => argument !== '--')?.trim().toLowerCase();
if (!email) {
  throw new Error('usage: pnpm admin:set -- user@example.com');
}

const url =
  process.env.SUPABASE_URL ||
  (process.env.SUPABASE_PROJECT_REF
    ? `https://${process.env.SUPABASE_PROJECT_REF}.supabase.co`
    : '');
const secret = process.env.SUPABASE_SECRET_KEY || process.env.SUPABASE_SERVICE_ROLE_KEY;
if (!url || !secret) {
  throw new Error('SUPABASE_PROJECT_REF (or SUPABASE_URL) and SUPABASE_SECRET_KEY are required');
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

const { error } = await supabase.auth.admin.updateUserById(target.id, {
  app_metadata: { ...target.app_metadata, role: 'admin' },
});
if (error) throw error;

console.log(`Administrator role assigned to ${email}. Sign out and back in to refresh the JWT.`);
