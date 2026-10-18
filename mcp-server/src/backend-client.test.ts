import { describe, expect, it, vi } from "vitest";
import { BackendApiError, CallperatorBackendClient } from "./backend-client.ts";

describe("CallperatorBackendClient", () => {
  it("forwards authentication, query values, JSON, and idempotency", async () => {
    const fetchImpl = vi
      .fn<typeof fetch>()
      .mockResolvedValue(Response.json({ id: "call-1" }, { status: 201 }));
    const client = new CallperatorBackendClient(
      new URL("https://api.example.com/root"),
      "secret-token",
      fetchImpl,
    );

    await client.request("/v1/calls", {
      method: "POST",
      query: { limit: 25, omitted: undefined },
      body: { hello: "world" },
      idempotencyKey: "request-1",
    });

    const [url, init] = fetchImpl.mock.calls[0]!;
    expect(String(url)).toBe("https://api.example.com/root/v1/calls?limit=25");
    const headers = new Headers(init?.headers);
    expect(headers.get("authorization")).toBe("Bearer secret-token");
    expect(headers.get("idempotency-key")).toBe("request-1");
    expect(init?.body).toBe(JSON.stringify({ hello: "world" }));
  });

  it("maps the public backend error envelope without leaking its body", async () => {
    const fetchImpl = vi.fn<typeof fetch>().mockResolvedValue(
      Response.json(
        {
          error: {
            code: "validation_error",
            message: "call is invalid",
            fields: { destination: "is required" },
          },
          secret: "do-not-leak",
        },
        { status: 422 },
      ),
    );
    const client = new CallperatorBackendClient(
      new URL("https://api.example.com"),
      "token",
      fetchImpl,
    );

    const error = await client.request("/v1/calls").catch((value) => value);
    expect(error).toBeInstanceOf(BackendApiError);
    expect(error).toMatchObject({
      status: 422,
      code: "validation_error",
      message: "call is invalid",
      fields: { destination: "is required" },
    });
    expect(JSON.stringify(error)).not.toContain("do-not-leak");
  });

  it("returns a stable error for network failures", async () => {
    const client = new CallperatorBackendClient(
      new URL("https://api.example.com"),
      "token",
      vi.fn<typeof fetch>().mockRejectedValue(new Error("private DNS detail")),
    );

    await expect(client.request("/v1/contacts")).rejects.toMatchObject({
      code: "backend_unavailable",
      message: "The Callperator API could not be reached",
    });
  });
});
