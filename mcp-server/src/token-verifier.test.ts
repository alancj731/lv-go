import {
  createLocalJWKSet,
  exportJWK,
  generateKeyPair,
  SignJWT,
  type CryptoKey,
} from "jose";
import { beforeAll, describe, expect, it } from "vitest";
import { createSupabaseTokenVerifier } from "./token-verifier.ts";

const issuer = new URL("https://project.supabase.co/auth/v1");
const jwksUrl = new URL(
  "https://project.supabase.co/auth/v1/.well-known/jwks.json",
);
let privateKey: CryptoKey;
let verifier: ReturnType<typeof createSupabaseTokenVerifier>;

beforeAll(async () => {
  const keyPair = await generateKeyPair("ES256");
  privateKey = keyPair.privateKey;
  const publicJwk = await exportJWK(keyPair.publicKey);
  const keySet = createLocalJWKSet({
    keys: [{ ...publicJwk, alg: "ES256", kid: "test-key", use: "sig" }],
  });
  verifier = createSupabaseTokenVerifier({ issuer, jwksUrl }, { keySet });
});

async function signToken(
  claims: Record<string, unknown> = {},
  options: {
    audience?: string;
    issuer?: string;
    subject?: string;
    expiration?: number;
  } = {},
): Promise<string> {
  return new SignJWT({
    role: "authenticated",
    client_id: "oauth-client-123",
    scope: "openid email",
    ...claims,
  })
    .setProtectedHeader({ alg: "ES256", kid: "test-key" })
    .setIssuer(options.issuer ?? issuer.toString())
    .setAudience(options.audience ?? "authenticated")
    .setSubject(options.subject ?? "user-123")
    .setIssuedAt()
    .setExpirationTime(
      options.expiration ?? Math.floor(Date.now() / 1000) + 3_600,
    )
    .sign(privateKey);
}

describe("Supabase OAuth token verifier", () => {
  it("returns the minimal authenticated MCP identity", async () => {
    const token = await signToken();
    await expect(verifier.verifyAccessToken(token)).resolves.toEqual({
      token,
      clientId: "oauth-client-123",
      scopes: ["openid", "email"],
      expiresAt: expect.any(Number),
      extra: { userId: "user-123" },
    });
  });

  it.each([
    ["wrong issuer", {}, { issuer: "https://attacker.example/auth/v1" }],
    ["wrong audience", {}, { audience: "anon" }],
    ["wrong role", { role: "anon" }, {}],
    ["missing OAuth client ID", { client_id: null }, {}],
    ["missing subject", {}, { subject: "" }],
    ["expired token", {}, { expiration: Math.floor(Date.now() / 1000) - 1 }],
  ])("rejects %s", async (_name, claims, options) => {
    const token = await signToken(claims, options);
    await expect(verifier.verifyAccessToken(token)).rejects.toMatchObject({
      code: "invalid_token",
    });
  });

  it("rejects malformed bearer values without leaking parser errors", async () => {
    await expect(verifier.verifyAccessToken("not-a-jwt")).rejects.toMatchObject(
      {
        code: "invalid_token",
        message: "The access token is invalid or expired",
      },
    );
  });
});
