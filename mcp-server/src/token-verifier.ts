import {
  OAuthError,
  OAuthErrorCode,
  type AuthInfo,
  type OAuthTokenVerifier,
} from "@modelcontextprotocol/server";
import { createRemoteJWKSet, jwtVerify, type JWTVerifyGetKey } from "jose";
import type { McpConfig } from "./config.ts";

type TokenVerifierOptions = {
  keySet?: JWTVerifyGetKey;
};

function invalidToken(): OAuthError {
  return new OAuthError(
    OAuthErrorCode.InvalidToken,
    "The access token is invalid or expired",
  );
}

function tokenScopes(scope: unknown): string[] {
  if (typeof scope !== "string") return [];
  return scope.split(/\s+/).filter(Boolean);
}

export function createSupabaseTokenVerifier(
  config: Pick<McpConfig, "issuer" | "jwksUrl">,
  options: TokenVerifierOptions = {},
): OAuthTokenVerifier {
  const keySet = options.keySet ?? createRemoteJWKSet(config.jwksUrl);

  return {
    async verifyAccessToken(token: string): Promise<AuthInfo> {
      try {
        const { payload } = await jwtVerify(token, keySet, {
          algorithms: ["ES256", "RS256"],
          audience: "authenticated",
          issuer: config.issuer.toString(),
        });

        const userId = payload.sub;
        const clientId = payload.client_id;
        const role = payload.role;
        const expiresAt = payload.exp;
        if (
          typeof userId !== "string" ||
          userId.length === 0 ||
          typeof clientId !== "string" ||
          clientId.length === 0 ||
          role !== "authenticated" ||
          typeof expiresAt !== "number"
        ) {
          throw invalidToken();
        }

        return {
          token,
          clientId,
          scopes: tokenScopes(payload.scope),
          expiresAt,
          extra: { userId },
        };
      } catch (error) {
        if (OAuthError.isInstance(error)) throw error;
        throw invalidToken();
      }
    },
  };
}
