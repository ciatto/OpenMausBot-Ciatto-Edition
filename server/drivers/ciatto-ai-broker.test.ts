import { mkdtemp, rm } from "node:fs/promises";
import { createServer, type Server } from "node:http";
import { join } from "node:path";
import { tmpdir } from "node:os";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { ProviderInstance } from "../contracts.ts";
import { recordEvents } from "../testing/events.ts";
import { CIATTO_AI_BROKER_URL, createCiattoAIProvider, createCiattoAITransport } from "./ciatto-ai-broker.ts";

describe("Ciatto AI private broker driver", () => {
  let root: string, socket: string, server: Server;
  let catalog: unknown, status: number;
  let requests: Array<{path: string; authorization?: string; body?: Record<string, unknown>}>;
  let providers: ProviderInstance[];
  beforeEach(async () => {
    root = await mkdtemp(join(tmpdir(), "ciatto-ai-"));
    socket = join(root, "ai.sock");
    requests = []; providers = []; status = 200;
    catalog = { data: [
      { id: "qa/text", supports_tools: false, supports_vision: false, context_window: 8192 },
      { id: "qa/tools", supports_tools: true, supports_vision: false },
      { id: "qa/unknown" },
    ] };
    server = createServer(async (req, res) => {
      const request = { path: req.url ?? "", authorization: req.headers.authorization, body: undefined as Record<string, unknown> | undefined };
      requests.push(request);
      if (request.path === "/v1/openai/models") {
        res.writeHead(200, {"content-type":"application/json"}); res.end(JSON.stringify(catalog)); return;
      }
      let text = "";
      for await (const chunk of req) text += chunk;
      request.body = JSON.parse(text);
      if (status !== 200) { res.writeHead(status, {"content-type":"application/json"}); res.end('{"error":{"message":"fixture unavailable"}}'); return; }
      if (request.body?.stream) {
        res.writeHead(200, {"content-type":"text/event-stream"});
        res.end('data: {"choices":[{"delta":{"content":"OK"},"finish_reason":"stop"}]}\n\ndata: [DONE]\n\n');
      } else {
        res.writeHead(200, {"content-type":"application/json"});
        res.end('{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}');
      }
    });
    await new Promise<void>(resolve => server.listen(socket, resolve));
  });
  afterEach(async () => {
    await Promise.all(providers.map(p => p.dispose()));
    server.closeAllConnections();
    await new Promise<void>(resolve => server.close(() => resolve()));
    await rm(root, {recursive:true, force:true});
  });
  async function provider(path = socket) {
    const p = await createCiattoAIProvider({ instanceId:"ciatto-qa", displayName:"QA", environment:{}, enabled:true, config:{} }, createCiattoAITransport(path));
    providers.push(p); return p;
  }
  it("uses only the socket, authorized catalog and text completion", async () => {
    const p = await provider();
    expect(p.models.options.map(x=>x.id)).toEqual(["qa/text"]);
    expect(await p.snapshot()).toMatchObject({state:"available",authenticated:true});
    expect(p.adapter.capabilities.customMcp).toBe(false);
    expect(p.adapter.capabilities.computerMcp).toBeFalsy();
    expect(await p.generateText!("hello")).toBe("OK");
    expect(requests.at(-1)).toMatchObject({path:"/v1/openai/chat/completions",body:{model:"qa/text",messages:[{role:"user",content:"hello"}],stream:false}});
    expect(requests.every(x=>x.authorization===undefined)).toBe(true);
    const count = requests.length;
    await expect(p.generateText!("hello",{model:"qa/tools"})).rejects.toThrow("Model not authorized");
    expect(requests).toHaveLength(count);
  });
  it("fails closed when absent or when the catalog becomes invalid", async () => {
    const missing = await provider(join(root,"absent.sock"));
    expect(await missing.snapshot()).toMatchObject({state:"unavailable"});
    await expect(missing.generateText!("hello")).rejects.toThrow("broker unavailable");
    const p = await provider();
    catalog = { data: [{id:"qa/tools",supports_tools:true,supports_vision:false}] };
    await p.refreshModels!();
    expect(p.models.options).toEqual([]);
    expect(await p.snapshot()).toMatchObject({state:"unavailable"});
  });
  it("rejects arbitrary paths and strips caller headers", async () => {
    const transport = createCiattoAITransport(socket);
    try {
      await expect(transport.send("https://example.invalid/models",{})).rejects.toThrow("route not allowed");
      await expect(transport.send(CIATTO_AI_BROKER_URL+"/models?x=1",{})).rejects.toThrow("route not allowed");
      const response = await transport.send(CIATTO_AI_BROKER_URL+"/models",{headers:{authorization:"Bearer synthetic-caller"}});
      await response.text();
      expect(requests).toHaveLength(1);
      expect(requests[0].authorization).toBeUndefined();
    } finally { await transport.close(); }
  });
  it("streams a text turn and finishes successfully", async () => {
    const p = await provider();
    const events = recordEvents(p.adapter);
    try {
      await p.adapter.sendTurn({threadId:"qa-stream",text:"hello"});
      expect(await events.until(e => e.type === "turn.completed")).toMatchObject({ok:true});
      expect(requests.filter(x=>x.path.endsWith("/chat/completions"))).toHaveLength(1);
      expect(requests.at(-1)?.body).toMatchObject({stream:true,stream_options:{include_usage:true}});
      expect(events.events.some(e=>e.type==="content.delta")).toBe(true);
    } finally { events.stop(); }
  });
  it("does not retry generation after an upstream failure", async () => {
    const p = await provider();
    status = 502;
    const events = recordEvents(p.adapter);
    try {
      await p.adapter.sendTurn({threadId:"qa-failure",text:"hello"});
      expect(await events.until(e => e.type === "turn.completed")).toMatchObject({ok:false});
      expect(requests.filter(x=>x.path.endsWith("/chat/completions"))).toHaveLength(1);
    } finally { events.stop(); }
  });
});
