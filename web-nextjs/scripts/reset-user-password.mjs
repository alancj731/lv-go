import { createClient } from "@supabase/supabase-js";

const args = process.argv.slice(2).filter((argument) => argument !== "--");
const identifiers = args.filter((argument) => !argument.startsWith("--"));
const identifier = identifiers[0]?.trim();
const passwordFromStdin = args.includes("--password-stdin");
const unknownOption = args.find(
  (argument) => argument.startsWith("--") && argument !== "--password-stdin",
);

if (!identifier || identifiers.length !== 1 || unknownOption) {
  throw new Error(
    "usage: pnpm password:reset -- <email-or-user-id> [--password-stdin]",
  );
}

const url =
  process.env.SUPABASE_URL ||
  (process.env.SUPABASE_PROJECT_REF
    ? `https://${process.env.SUPABASE_PROJECT_REF}.supabase.co`
    : "");
const secret =
  process.env.SUPABASE_SECRET_KEY || process.env.SUPABASE_SERVICE_ROLE_KEY;
if (!url || !secret) {
  throw new Error(
    "SUPABASE_PROJECT_REF (or SUPABASE_URL) and SUPABASE_SECRET_KEY (or SUPABASE_SERVICE_ROLE_KEY) are required",
  );
}

const password = passwordFromStdin
  ? await readPasswordFromStdin()
  : await promptForPassword();
if (password.length < 8) {
  throw new Error("new password must be at least 8 characters");
}

const supabase = createClient(url, secret, {
  auth: { autoRefreshToken: false, persistSession: false },
});

const target = await findUser(identifier);
const { error } = await supabase.auth.admin.updateUserById(target.id, {
  password,
});
if (error) throw error;

console.log(`Password reset for ${target.email || target.id}.`);

async function findUser(value) {
  if (isUuid(value)) {
    const { data, error } = await supabase.auth.admin.getUserById(value);
    if (error) throw error;
    if (!data.user) throw new Error(`Supabase user not found: ${value}`);
    return data.user;
  }

  const email = value.toLowerCase();
  for (let page = 1; page <= 100; page += 1) {
    const { data, error } = await supabase.auth.admin.listUsers({
      page,
      perPage: 100,
    });
    if (error) throw error;

    const user = data.users.find(
      (candidate) => candidate.email?.toLowerCase() === email,
    );
    if (user) return user;
    if (data.users.length < 100) break;
  }

  throw new Error(`Supabase user not found: ${value}`);
}

function isUuid(value) {
  return /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(
    value,
  );
}

async function promptForPassword() {
  if (!process.stdin.isTTY || !process.stdout.isTTY) {
    throw new Error(
      "interactive terminal required; use --password-stdin for piped input",
    );
  }

  const password = await readHidden("New password: ");
  const confirmation = await readHidden("Confirm password: ");
  if (password !== confirmation) throw new Error("passwords do not match");
  return password;
}

async function readPasswordFromStdin() {
  if (process.stdin.isTTY) {
    throw new Error(
      "--password-stdin requires the password to be piped on standard input",
    );
  }

  let input = "";
  for await (const chunk of process.stdin) input += chunk;
  const password = input.replace(/[\r\n]+$/, "");
  if (!password) throw new Error("no password received on standard input");
  if (/[\r\n]/.test(password))
    throw new Error("password input must contain exactly one line");
  return password;
}

function readHidden(prompt) {
  return new Promise((resolve, reject) => {
    const previousRawMode = process.stdin.isRaw;
    let value = "";

    const cleanup = () => {
      process.stdin.off("data", onData);
      process.stdin.setRawMode(Boolean(previousRawMode));
      process.stdin.pause();
    };

    const finish = (result) => {
      cleanup();
      process.stdout.write("\n");
      resolve(result);
    };

    const onData = (chunk) => {
      for (const character of chunk) {
        if (character === "\u0003") {
          cleanup();
          process.stdout.write("\n");
          reject(new Error("password reset cancelled"));
          return;
        }
        if (character === "\r" || character === "\n") {
          finish(value);
          return;
        }
        if (character === "\u007f" || character === "\b") {
          value = value.slice(0, -1);
          continue;
        }
        if (character >= " ") value += character;
      }
    };

    process.stdout.write(prompt);
    process.stdin.setEncoding("utf8");
    process.stdin.setRawMode(true);
    process.stdin.resume();
    process.stdin.on("data", onData);
  });
}
