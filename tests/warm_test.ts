// Tests for the warming service and the /api/warm route
import { assertEquals, assertRejects } from "@std/assert";
import { app } from "../src/app.ts";
import { warmServices } from "../src/warm.ts";

const TOKEN_URL =
  "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token";
const LIST_URL =
  "https://run.googleapis.com/v2/projects/mklv-infrastructure/locations/us-west1/services";

type Handler = (url: string) => Response | Promise<Response>;

// Replace fetch for one test and silence the service's console output.
async function withFetch(handler: Handler, fn: () => Promise<void>) {
  const originalFetch = globalThis.fetch;
  const originalLog = console.log;
  const originalError = console.error;
  globalThis.fetch = ((input: RequestInfo | URL) => {
    const url = typeof input === "string"
      ? input
      : input instanceof URL
      ? input.toString()
      : input.url;
    return Promise.resolve(handler(url));
  }) as typeof globalThis.fetch;
  console.log = () => {};
  console.error = () => {};
  try {
    await fn();
  } finally {
    globalThis.fetch = originalFetch;
    console.log = originalLog;
    console.error = originalError;
  }
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

Deno.test("warmServices fails when the metadata token request fails", async () => {
  await withFetch(() => new Response("no", { status: 500 }), async () => {
    await assertRejects(
      () => warmServices(),
      Error,
      "Failed to get access token: 500",
    );
  });
});

Deno.test("warmServices fails when the Cloud Run API returns an error", async () => {
  await withFetch((url) => {
    if (url === TOKEN_URL) return json({ access_token: "t" });
    return new Response("denied", { status: 403 });
  }, async () => {
    await assertRejects(
      () => warmServices(),
      Error,
      "Cloud Run API error 403: denied",
    );
  });
});

Deno.test("warmServices returns nothing when the API lists no services", async () => {
  await withFetch((url) => {
    if (url === TOKEN_URL) return json({ access_token: "t" });
    return json({});
  }, async () => {
    assertEquals(await warmServices(), []);
  });
});

Deno.test("warmServices warms only services labeled warm=true", async () => {
  const services = [
    { name: "projects/p/services/ok", uri: "https://ok.test" },
    { name: "projects/p/services/bad", uri: "https://bad.test" },
    { name: "projects/p/services/throws", uri: "https://throws.test" },
    { name: "projects/p/services/rejects", uri: "https://rejects.test" },
    { name: "projects/p/services/cold", uri: "https://cold.test" },
    {
      name: "projects/p/services/unlabeled",
      uri: "https://unlabeled.test",
    },
  ].map((svc) =>
    svc.name.endsWith("unlabeled") ? svc : {
      ...svc,
      labels: { warm: svc.name.endsWith("cold") ? "false" : "true" },
    }
  );

  await withFetch((url) => {
    if (url === TOKEN_URL) return json({ access_token: "t" });
    if (url === LIST_URL) return json({ services });
    if (url === "https://ok.test/health") return new Response("OK");
    if (url === "https://bad.test/health") {
      return new Response("down", { status: 503 });
    }
    if (url === "https://throws.test/health") throw new Error("refused");
    // A non-Error rejection, to cover the String(err) path
    return Promise.reject("boom");
  }, async () => {
    const results = await warmServices();
    const byService = Object.fromEntries(results.map((r) => [r.service, r]));

    assertEquals(results.length, 4);
    assertEquals(byService.ok.status, "ok");
    assertEquals(byService.ok.url, "https://ok.test/health");
    assertEquals(byService.bad.status, "error");
    assertEquals(byService.bad.error, "HTTP 503");
    assertEquals(byService.throws.status, "error");
    assertEquals(byService.throws.error, "refused");
    assertEquals(byService.rejects.status, "error");
    assertEquals(byService.rejects.error, "boom");
  });
});

Deno.test("POST /api/warm returns a summary of the warm run", async () => {
  const services = [
    {
      name: "projects/p/services/ok",
      uri: "https://ok.test",
      labels: { warm: "true" },
    },
    {
      name: "projects/p/services/bad",
      uri: "https://bad.test",
      labels: { warm: "true" },
    },
  ];
  await withFetch((url) => {
    if (url === TOKEN_URL) return json({ access_token: "t" });
    if (url === LIST_URL) return json({ services });
    if (url === "https://ok.test/health") return new Response("OK");
    return new Response("down", { status: 500 });
  }, async () => {
    const res = await app.fetch(
      new Request("http://localhost/api/warm", { method: "POST" }),
    );
    assertEquals(res.status, 200);
    const summary = await res.json();
    assertEquals(summary.total, 2);
    assertEquals(summary.success, 1);
    assertEquals(summary.failed, 1);
    assertEquals(typeof summary.timestamp, "string");
  });
});
