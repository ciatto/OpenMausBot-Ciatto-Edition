// Not registered in BUILT_IN_DRIVERS: host-side composition requires a
// certified tenant/workspace boundary. No workspace config chooses a socket.
import { isAbsolute } from "node:path";
import { Agent, fetch as unixFetch } from "undici";
import type { DriverCreateInput, ModelCatalog, ProviderInstance } from "../contracts.ts";
import { createOpenAIChatRuntime } from "./openai-chat.ts";

export const CIATTO_AI_BROKER_URL = "http://ciatto-ai-broker.invalid/v1/openai";
const MAX_CATALOG_BYTES = 512 * 1024;
const EMPTY: ModelCatalog = { default: "", options: [] };

export function createCiattoAITransport(socketPath: string) {
  if (!isAbsolute(socketPath) || socketPath.includes("\0")) throw new Error("Invalid broker socket");
  const agent = new Agent({ connect: { socketPath }, connections: 4 });
  const send = async (url: string, init: RequestInit): Promise<Response> => {
    const method = init.method ?? "GET";
    const models = method === "GET" && url === CIATTO_AI_BROKER_URL + "/models";
    const completion = method === "POST" && url === CIATTO_AI_BROKER_URL + "/chat/completions";
    if (!models && !completion) throw new Error("Broker route not allowed");
    if (models && init.body != null) throw new Error("Model catalog must not have a body");
    if (completion && typeof init.body !== "string") throw new Error("Expected a text completion request");
    // Fixed path, no caller headers, credentials, redirects or TCP fallback.
    return unixFetch(url, {
      method, redirect: "error", dispatcher: agent,
      signal: init.signal ?? undefined,
      headers: completion ? { "content-type": "application/json" } : {},
      ...(completion ? { body: init.body as string } : {}),
    }) as unknown as Promise<Response>;
  };
  return { send, close: () => agent.destroy() };
}

type Transport = ReturnType<typeof createCiattoAITransport>;

async function readCatalog(response: Response): Promise<ModelCatalog> {
  if (!response.ok || !response.body || !response.headers.get("content-type")?.includes("application/json")) {
    await response.body?.cancel().catch(() => {});
    throw new Error("Ciatto AI catalog unavailable");
  }
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let bytes = 0, body = "";
  try {
    for (;;) {
      const item = await reader.read();
      if (item.done) break;
      bytes += item.value.byteLength;
      if (bytes > MAX_CATALOG_BYTES) throw new Error("Ciatto AI catalog too large");
      body += decoder.decode(item.value, { stream: true });
    }
    body += decoder.decode();
  } finally { await reader.cancel().catch(() => {}); }
  const json = JSON.parse(body) as { data?: unknown };
  if (!Array.isArray(json.data)) throw new Error("Invalid Ciatto AI catalog");
  const found = new Map<string, ModelCatalog["options"][number]>();
  for (const row of json.data) {
    if (!row || typeof row !== "object" || typeof row.id !== "string" || !row.id.trim() ||
        row.id.length > 256 || row.id !== row.id.trim() || /[\u0000-\u001f\u007f]/u.test(row.id) ||
        row.supports_tools !== false || row.supports_vision !== false) continue;
    found.set(row.id, { id: row.id, label: row.id,
      ...(Number.isSafeInteger(row.context_window) && row.context_window > 0 ? { contextWindow: row.context_window } : {}) });
  }
  const options = [...found.values()];
  if (!options.length) throw new Error("No authorized text models");
  return { default: options[0].id, options };
}

export async function createCiattoAIProvider(input: DriverCreateInput<{ model?: string }>, transport: Transport): Promise<ProviderInstance> {
  let catalog: ModelCatalog = EMPTY;
  let checkedAt = 0;
  let refreshInFlight: Promise<void> | undefined;
  const refresh = () => {
    refreshInFlight ??= (async () => {
      try {
        const next = await readCatalog(await transport.send(CIATTO_AI_BROKER_URL + "/models", {
          signal: AbortSignal.timeout(5_000),
        }));
        const preferred = input.config.model;
        catalog = preferred && next.options.some(model => model.id === preferred) ? { ...next, default: preferred } : next;
      } catch { catalog = EMPTY; }
      finally { checkedAt = Date.now(); }
    })().finally(() => { refreshInFlight = undefined; });
    return refreshInFlight;
  };
  const ensure = async () => {
    if (Date.now() - checkedAt >= 10_000) await refresh();
    if (!catalog.options.length) throw new Error("Ciatto AI broker unavailable");
  };
  await refresh();
  const runtime = createOpenAIChatRuntime({
    input, driverKind: "ciatto-ai", apiKey: "", apiUrl: CIATTO_AI_BROKER_URL,
    privateTransport: transport.send, models: () => catalog, refreshModels: refresh,
    tools: false, computerUse: false, imageInput: () => false, reasoning: false,
    prepareTurn: async () => { await ensure(); },
    serverUnavailable: async () => {
      try { await ensure(); return null; } catch { return { reason: "Ciatto AI broker unavailable" }; }
    },
    requestBody: (model, messages, stream) => {
      if (!catalog.options.some(item => item.id === model)) throw new Error("Model not authorized");
      if (messages.some(m => m.role === "tool" || typeof m.content !== "string" || m.tool_calls?.length || m.tool_call_id)) {
        throw new Error("Ciatto AI broker supports text only");
      }
      return { model, messages: messages.map(m => ({ role: m.role, content: m.content })),
        stream, ...(stream ? { stream_options: { include_usage: true } } : {}) };
    },
    httpErrorLabel: "Ciatto AI", missingKeyError: "Ciatto AI broker unavailable",
    unavailableReason: "Ciatto AI broker unavailable", timeoutMs: 180_000,
    billing: "metered", includeUsageInCompleted: true,
    nativeLog: {
      source: "ciatto-ai.broker.chat.completions",
      outgoing: (_turn, messages, model) => ({ model, messageCount: messages.length }),
      incoming: ({ text, usage }) => ({ textLength: text.length, usage }),
    },
  });
  return {
    ...runtime,
    get models() { return catalog; },
    generateText: async (prompt, options) => { await ensure(); return runtime.generateText!(prompt, options); },
    dispose: async () => { try { await runtime.dispose(); } finally { await transport.close(); } },
  };
}
