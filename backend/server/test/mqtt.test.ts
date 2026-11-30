import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { after, before, describe, it } from "node:test";
import mqtt, { type MqttClient } from "mqtt";
import pg from "pg";
import request from "supertest";
import { createApp, type App } from "../src/app.js";
import { loadConfig, type AppConfig, type DbConfig } from "../src/config.js";
import type { AedesBroker } from "../src/mqtt/aedes-broker.js";
import { SchemaValidator } from "../src/protocol/schema-validator.js";

const ADMIN = "test-admin-token";
const drivers: { name: string; db: DbConfig; reset?: () => Promise<void> }[] = [{ name: "sqlite", db: { driver: "sqlite", sqlitePath: ":memory:" } }];
if (process.env.TEST_POSTGRES_URL) {
  const url = process.env.TEST_POSTGRES_URL;
  drivers.push({
    name: "postgres",
    db: { driver: "postgres", postgresUrl: url },
    async reset() {
      const c = new pg.Client({ connectionString: url });
      await c.connect();
      await c.query("drop schema public cascade; create schema public;");
      await c.end();
    },
  });
}

const config = (db: DbConfig): AppConfig => ({
  ...loadConfig({ PAIRING_SECRET: "test-secret", ADMIN_TOKEN: ADMIN, PUBLIC_BASE_URL: "https://kiosk.test" }),
  db,
  registerLimit: { perIp: 1000, perDevice: 100 },
  mqtt: { broker: "embedded", host: "127.0.0.1", port: 0 },
});

async function waitFor<T>(fn: () => Promise<T | undefined | false> | T | undefined | false, what: string, ms = 3000): Promise<T> {
  const end = Date.now() + ms;
  for (;;) {
    const v = await fn();
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 20));
  }
}

for (const drv of drivers) {
  describe(`MQTT (${drv.name})`, () => {
    let app: App;
    let http: ReturnType<typeof request>;
    let schemas: SchemaValidator;
    let brokerUrl: string;
    const clients: MqttClient[] = [];
    const output: string[] = [];
    const origOut = process.stdout.write.bind(process.stdout);
    const origErr = process.stderr.write.bind(process.stderr);

    before(async () => {
      await drv.reset?.();
      const cfg = config(drv.db);
      schemas = new SchemaValidator(cfg.protocolSchemasDir);
      const capture = (orig: typeof origOut) => ((chunk: unknown, ...rest: unknown[]) => {
        output.push(String(chunk));
        return (orig as (...a: unknown[]) => boolean)(chunk, ...rest);
      }) as typeof origOut;
      process.stdout.write = capture(origOut);
      process.stderr.write = capture(origErr);
      app = await createApp(cfg, { logger: false });
      http = request(app.nest.getHttpServer());
      brokerUrl = `mqtt://127.0.0.1:${(app.broker as AedesBroker).address()!.port}`;
    });
    after(async () => {
      for (const c of clients) c.end(true);
      process.stdout.write = origOut;
      process.stderr.write = origErr;
      await app.close();
    });

    const admin = () => ({ Authorization: `Bearer ${ADMIN}` });
    const register = async () => {
      const code = (await http.post("/api/v1/admin/pairing-codes").set(admin()).send({})).body.code;
      const uuid = randomUUID();
      const res = await http.post("/api/v1/devices/register").send({
        device_uuid: uuid,
        device_name: "Lobby Display",
        hardware_model: "raspberry-pi-zero-2-w",
        software_version: "0.1.0",
        capabilities: { display_width: 1920, display_height: 1080, wifi: true },
        pairing_code: code,
      });
      assert.equal(res.status, 201, JSON.stringify(res.body));
      return { uuid, token: res.body.device_token as string };
    };
    const connect = async (uuid: string, password: string, clientId = uuid) => {
      const c = await mqtt.connectAsync(brokerUrl, {
        clientId,
        username: uuid,
        password,
        clean: false,
        keepalive: 60,
        reconnectPeriod: 0,
        connectTimeout: 2000,
        will: { topic: `kiosk/${uuid}/status`, payload: Buffer.from('{"state":"offline"}'), qos: 1, retain: true },
      });
      clients.push(c);
      return c;
    };
    const connectFails = async (uuid: string, password: string, clientId = uuid) => {
      await assert.rejects(connect(uuid, password, clientId), /Bad username or password|Connection refused|Not authorized/i);
    };
    const detail = async (uuid: string) => (await http.get(`/api/v1/admin/devices/${uuid}`).set(admin())).body;
    const nextMessage = (c: MqttClient, topic: string) =>
      new Promise<unknown>((resolve) => {
        const on = (t: string, p: Buffer) => {
          if (t !== topic) return;
          c.off("message", on);
          resolve(JSON.parse(p.toString()));
        };
        c.on("message", on);
      });

    it("authenticates with UUID + token and tracks online/offline", async () => {
      const { uuid, token } = await register();
      const c = await connect(uuid, token);
      await waitFor(async () => (await detail(uuid)).online, "online");
      const list = await http.get("/api/v1/admin/devices").set(admin());
      assert.equal(list.body.find((d: { uuid: string }) => d.uuid === uuid).online, true);

      await c.endAsync();
      await waitFor(async () => (await detail(uuid)).online === false, "offline");
    });

    it("rejects wrong token, mismatched client id, and another device's token", async () => {
      const a = await register();
      const b = await register();
      await connectFails(a.uuid, "dt_wrong");
      await connectFails(a.uuid, a.token, randomUUID());
      await connectFails(a.uuid, b.token);
      await connectFails("not-a-uuid", a.token, "not-a-uuid");
    });

    it("enforces topic ACLs", async () => {
      const a = await register();
      const b = await register();
      const c = await connect(a.uuid, a.token);
      const own = await c.subscribeAsync([`kiosk/${a.uuid}/commands`, `kiosk/${a.uuid}/metadata`, `kiosk/${a.uuid}/image/available`], { qos: 1 });
      assert.deepEqual(own.map((g) => g.qos), [1, 1, 1]);
      for (const t of [`kiosk/${b.uuid}/commands`, "kiosk/+/commands", "#", `kiosk/${a.uuid}/status`, `kiosk/${a.uuid}/#`]) {
        // SUBACK 0x80; mqtt.js reports it as a rejection carrying the packet.
        await assert.rejects(c.subscribeAsync(t, { qos: 1 }), (e: { packet?: { granted?: number[] } }) => e.packet?.granted?.[0] === 128, `subscribe ${t} should be denied`);
      }
      assert.ok(c.connected, "denied subscribes keep the connection");
      // Publishing as another device: denied (connection closed), never recorded.
      const ev = { event_id: randomUUID(), type: "boot", occurred_at: new Date().toISOString(), severity: "info" };
      c.publish(`kiosk/${b.uuid}/events`, JSON.stringify(ev), { qos: 0 });
      await new Promise((r) => setTimeout(r, 200));
      assert.equal((await detail(b.uuid)).events.length, 0);
    });

    it("records heartbeats and events, ignores invalid payloads", async () => {
      const { uuid, token } = await register();
      const c = await connect(uuid, token);
      await c.publishAsync(`kiosk/${uuid}/heartbeat`, "not json");
      await c.publishAsync(`kiosk/${uuid}/events`, JSON.stringify({ type: "boot" }), { qos: 1 });
      const hb = { sent_at: new Date().toISOString(), uptime_s: 42, software_version: "0.2.0", config_version: 1, mem_available_kb: 300000 };
      await c.publishAsync(`kiosk/${uuid}/heartbeat`, JSON.stringify(hb));
      const ev = { event_id: randomUUID(), type: "boot", occurred_at: new Date().toISOString(), severity: "info", message: "hello" };
      await c.publishAsync(`kiosk/${uuid}/events`, JSON.stringify(ev), { qos: 1 });
      const d = await waitFor(async () => {
        const d = await detail(uuid);
        return d.last_heartbeat?.uptime_s === 42 && d.events.length === 1 && d;
      }, "heartbeat and event");
      assert.equal(d.software_version, "0.2.0");
      assert.equal(d.events[0].event_id, ev.event_id);
      assert.equal(d.events[0].message, "hello");
    });

    it("delivers retained metadata and config changes", async () => {
      const { uuid, token } = await register();
      const c = await connect(uuid, token);
      const first = nextMessage(c, `kiosk/${uuid}/metadata`);
      await c.subscribeAsync(`kiosk/${uuid}/metadata`, { qos: 1 });
      const m1 = (await first) as { config_version: number };
      assert.equal(schemas.check("mqtt/metadata", m1), null);
      assert.equal(m1.config_version, 1);

      const next = nextMessage(c, `kiosk/${uuid}/metadata`);
      const res = await http.patch(`/api/v1/admin/devices/${uuid}/config`).set(admin()).send({ rotation: 90, heartbeat_interval_s: 30 });
      assert.equal(res.status, 200, JSON.stringify(res.body));
      assert.equal(res.body.config.config_version, 2);
      const m2 = (await next) as { config_version: number };
      assert.equal(m2.config_version, 2);

      const cfg = await http.get("/api/v1/devices/config").set("Authorization", `Bearer ${token}`);
      assert.equal(cfg.body.config.display.rotation, 90);
      assert.equal(cfg.body.config.heartbeat_interval_s, 30);

      assert.equal((await http.patch(`/api/v1/admin/devices/${uuid}/config`).set(admin()).send({ rotation: 45 })).status, 400);
      assert.equal((await http.patch(`/api/v1/admin/devices/${uuid}/config`).set(admin()).send({ bogus: 1 })).status, 400);
      assert.equal((await detail(uuid)).config.config_version, 2, "rejected patches do not bump the version");
    });

    it("sends commands", async () => {
      const { uuid, token } = await register();
      const c = await connect(uuid, token);
      await c.subscribeAsync(`kiosk/${uuid}/commands`, { qos: 1 });
      const got = nextMessage(c, `kiosk/${uuid}/commands`);
      const res = await http.post(`/api/v1/admin/devices/${uuid}/commands`).set(admin()).send({ type: "identify", params: { duration_s: 30 } });
      assert.equal(res.status, 202, JSON.stringify(res.body));
      const cmd = (await got) as { command_id: string; type: string };
      assert.equal(schemas.check("mqtt/command", cmd), null);
      assert.equal(cmd.command_id, res.body.command_id);
      assert.equal(cmd.type, "identify");

      assert.equal((await http.post(`/api/v1/admin/devices/${uuid}/commands`).set(admin()).send({ type: "selfdestruct" })).status, 400);
      assert.equal((await http.post(`/api/v1/admin/devices/${randomUUID()}/commands`).set(admin()).send({ type: "restart" })).status, 404);
    });

    it("queues QoS 1 commands for a briefly offline device", async () => {
      const { uuid, token } = await register();
      const c1 = await connect(uuid, token);
      await c1.subscribeAsync(`kiosk/${uuid}/commands`, { qos: 1 });
      await c1.endAsync();
      await waitFor(async () => (await detail(uuid)).online === false, "offline");
      const res = await http.post(`/api/v1/admin/devices/${uuid}/commands`).set(admin()).send({ type: "refresh" });
      assert.equal(res.status, 202);
      const c2 = mqtt.connect(brokerUrl, { clientId: uuid, username: uuid, password: token, clean: false, reconnectPeriod: 0 });
      clients.push(c2);
      const cmd = (await nextMessage(c2, `kiosk/${uuid}/commands`)) as { command_id: string };
      assert.equal(cmd.command_id, res.body.command_id);
    });

    it("revoking a device drops its session and blocks reconnects", async () => {
      const { uuid, token } = await register();
      const c = await connect(uuid, token);
      const closed = new Promise<void>((r) => c.once("close", () => r()));
      assert.equal((await http.post(`/api/v1/admin/devices/${uuid}/revoke`).set(admin())).status, 204);
      await closed;
      await connectFails(uuid, token);
      assert.equal((await http.post(`/api/v1/admin/devices/${uuid}/commands`).set(admin()).send({ type: "restart" })).status, 409);
    });

    it("deleting a device drops its session, data and retained state", async () => {
      const { uuid, token } = await register();
      const c = await connect(uuid, token);
      await c.publishAsync(`kiosk/${uuid}/events`, JSON.stringify({ event_id: randomUUID(), type: "boot", occurred_at: new Date().toISOString(), severity: "info" }), { qos: 1 });
      await waitFor(async () => (await detail(uuid)).events?.length === 1, "event stored");
      const closed = new Promise<void>((r) => c.once("close", () => r()));
      assert.equal((await http.delete(`/api/v1/admin/devices/${uuid}`).set(admin())).status, 204);
      await closed;
      assert.equal((await http.get(`/api/v1/admin/devices/${uuid}`).set(admin())).status, 404);
      assert.equal((await http.delete(`/api/v1/admin/devices/${uuid}`).set(admin())).status, 404);
      assert.equal((await http.get("/api/v1/devices/config").set("Authorization", `Bearer ${token}`)).status, 401);
      await connectFails(uuid, token);

      // Re-commissioning the same UUID starts from scratch.
      const code = (await http.post("/api/v1/admin/pairing-codes").set(admin()).send({})).body.code;
      const again = await http.post("/api/v1/devices/register").send({
        device_uuid: uuid, device_name: "Again", hardware_model: "raspberry-pi-zero-2-w", software_version: "0.1.0",
        capabilities: { display_width: 1920, display_height: 1080, wifi: true }, pairing_code: code,
      });
      assert.equal(again.status, 201);
      assert.equal(again.body.config.config_version, 1, "a deleted device starts fresh");
      assert.equal((await detail(uuid)).events.length, 0);
    });

    it("last will marks a dropped device offline", async () => {
      const { uuid, token } = await register();
      const c = await connect(uuid, token);
      await c.publishAsync(`kiosk/${uuid}/status`, JSON.stringify({ state: "online", software_version: "0.3.0" }), { qos: 1, retain: true });
      await waitFor(async () => (await detail(uuid)).software_version === "0.3.0", "status online");
      c.stream.destroy(); // no DISCONNECT packet: broker sends the will
      await waitFor(async () => (await detail(uuid)).online === false, "offline after drop");
    });

    it("never prints device tokens", async () => {
      const { uuid, token } = await register();
      await connectFails(uuid, token + "x");
      const c = await connect(uuid, token);
      await c.endAsync();
      assert.ok(!output.join("").includes(token), "device token leaked to output");
    });
  });
}
