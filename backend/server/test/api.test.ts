import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { after, before, describe, it } from "node:test";
import pg from "pg";
import request from "supertest";
import { createApp, type App } from "../src/app.js";
import { Clock } from "../src/common/clock.js";
import { loadConfig, type AppConfig, type DbConfig } from "../src/config.js";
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
  ...loadConfig({ PAIRING_SECRET: "test-secret", ADMIN_TOKEN: ADMIN, PUBLIC_BASE_URL: "https://kiosk.test", MQTT_PUBLIC_URL: "mqtts://kiosk.test:8883" }),
  db,
  registerLimit: { perIp: 1000, perDevice: 10 }, // every test request comes from 127.0.0.1
  mqtt: { broker: "embedded", host: "127.0.0.1", port: 0 },
});

const newUuid = () => randomUUID(); // v4, lowercase
const registerBody = (uuid: string, code: string, extra: object = {}) => ({
  device_uuid: uuid,
  device_name: "Lobby Display",
  hardware_model: "raspberry-pi-zero-w",
  software_version: "0.1.0",
  capabilities: { display_width: 1920, display_height: 1080, wifi: true },
  pairing_code: code,
  ...extra,
});

for (const drv of drivers) {
  describe(`API (${drv.name})`, () => {
    let app: App;
    let http: ReturnType<typeof request>;
    let schemas: SchemaValidator;
    const output: string[] = [];
    const origOut = process.stdout.write.bind(process.stdout);
    const origErr = process.stderr.write.bind(process.stderr);

    before(async () => {
      await drv.reset?.();
      const cfg = config(drv.db);
      schemas = new SchemaValidator(cfg.protocolSchemasDir);
      // Capture everything the server prints so tests can assert no secrets leak.
      const capture = (orig: typeof origOut) => ((chunk: unknown, ...rest: unknown[]) => {
        output.push(String(chunk));
        return (orig as (...a: unknown[]) => boolean)(chunk, ...rest);
      }) as typeof origOut;
      process.stdout.write = capture(origOut);
      process.stderr.write = capture(origErr);
      app = await createApp(cfg, { clock: new Clock() });
      http = request(app.nest.getHttpServer());
    });
    after(async () => {
      process.stdout.write = origOut;
      process.stderr.write = origErr;
      await app.close();
    });

    const newCode = async (body: object = {}) => {
      const res = await http.post("/api/v1/admin/pairing-codes").set("Authorization", `Bearer ${ADMIN}`).send(body);
      assert.equal(res.status, 201, JSON.stringify(res.body));
      assert.match(res.body.code, /^[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}$/);
      return res.body.code as string;
    };
    const expectError = (res: request.Response, status: number, code: string) => {
      assert.equal(res.status, status, JSON.stringify(res.body));
      assert.equal(res.body.error?.code, code);
      assert.equal(schemas.check("rest/error", res.body), null);
    };

    it("health", async () => {
      const res = await http.get("/api/v1/health");
      assert.equal(res.status, 200);
    });

    it("registers a device and returns a protocol-valid response", async () => {
      const uuid = newUuid();
      const code = await newCode();
      const res = await http.post("/api/v1/devices/register").send(registerBody(uuid, code));
      assert.equal(res.status, 201, JSON.stringify(res.body));
      assert.equal(schemas.check("rest/register.response", res.body), null);
      assert.equal(res.body.device_uuid, uuid);
      assert.equal(res.body.api_base_url, "https://kiosk.test/api/v1");
      assert.equal(res.body.mqtt.topic_prefix, `kiosk/${uuid}`);
      assert.equal(res.body.config.config_version, 1);
      const token = res.body.device_token;

      const cfg = await http.get("/api/v1/devices/config").set("Authorization", `Bearer ${token}`);
      assert.equal(cfg.status, 200);
      assert.equal(schemas.check("rest/config.response", cfg.body), null);
      assert.equal(cfg.body.config.device_name, "Lobby Display");

      const hb = await http
        .post("/api/v1/devices/heartbeat")
        .set("Authorization", `Bearer ${token}`)
        .send({ sent_at: new Date().toISOString(), uptime_s: 5, software_version: "0.1.1", config_version: 1, unknown_extra: true });
      assert.equal(hb.status, 204);

      const ev = { event_id: randomUUID(), type: "boot", occurred_at: new Date().toISOString(), severity: "info" };
      assert.equal((await http.post("/api/v1/devices/events").set("Authorization", `Bearer ${token}`).send(ev)).status, 202);
      assert.equal((await http.post("/api/v1/devices/events").set("Authorization", `Bearer ${token}`).send(ev)).status, 202, "duplicate event_id is accepted");

      const list = await http.get("/api/v1/admin/devices").set("Authorization", `Bearer ${ADMIN}`);
      const row = list.body.find((d: { uuid: string }) => d.uuid === uuid);
      assert.equal(row.software_version, "0.1.1");
      assert.equal(row.group, "default");
    });

    it("accepts lowercase codes without a hyphen", async () => {
      const code = (await newCode()).replace("-", "").toLowerCase();
      const res = await http.post("/api/v1/devices/register").send(registerBody(newUuid(), code));
      assert.equal(res.status, 201, JSON.stringify(res.body));
    });

    it("rejects unknown, used, and expired codes", async () => {
      expectError(await http.post("/api/v1/devices/register").send(registerBody(newUuid(), "ZZZZ-ZZZZ")), 403, "pairing_code_invalid");

      const code = await newCode();
      assert.equal((await http.post("/api/v1/devices/register").send(registerBody(newUuid(), code))).status, 201);
      expectError(await http.post("/api/v1/devices/register").send(registerBody(newUuid(), code)), 409, "pairing_code_used");

      const old = await newCode({ ttl_minutes: 15 });
      app.clock.advance(16 * 60_000);
      expectError(await http.post("/api/v1/devices/register").send(registerBody(newUuid(), old)), 410, "pairing_code_expired");
    });

    it("rejects invalid bodies with validation_failed", async () => {
      expectError(await http.post("/api/v1/devices/register").send(registerBody("NOT-A-UUID", "ABCD-1234")), 400, "validation_failed");
      expectError(
        await http.post("/api/v1/devices/register").set("Content-Type", "application/json").send("{not json"),
        400,
        "validation_failed",
      );
    });

    it("re-registration issues a new token and revokes the old one", async () => {
      const uuid = newUuid();
      const first = await http.post("/api/v1/devices/register").send(registerBody(uuid, await newCode()));
      const second = await http.post("/api/v1/devices/register").send(registerBody(uuid, await newCode(), { device_name: "Renamed" }));
      assert.equal(second.status, 201);
      assert.equal(second.body.config.config_version, 2);
      assert.equal(second.body.config.device_name, "Renamed");
      expectError(await http.get("/api/v1/devices/config").set("Authorization", `Bearer ${first.body.device_token}`), 401, "unauthorized");
      assert.equal((await http.get("/api/v1/devices/config").set("Authorization", `Bearer ${second.body.device_token}`)).status, 200);
    });

    it("revoked devices get device_revoked", async () => {
      const uuid = newUuid();
      const reg = await http.post("/api/v1/devices/register").send(registerBody(uuid, await newCode()));
      assert.equal((await http.post(`/api/v1/admin/devices/${uuid}/revoke`).set("Authorization", `Bearer ${ADMIN}`)).status, 204);
      expectError(await http.get("/api/v1/devices/config").set("Authorization", `Bearer ${reg.body.device_token}`), 401, "device_revoked");
      expectError(await http.post(`/api/v1/admin/devices/${newUuid()}/revoke`).set("Authorization", `Bearer ${ADMIN}`), 404, "not_found");
    });

    it("requires auth", async () => {
      expectError(await http.get("/api/v1/devices/config"), 401, "unauthorized");
      expectError(await http.get("/api/v1/devices/config").set("Authorization", "Bearer dt_nope"), 401, "unauthorized");
      expectError(await http.get("/api/v1/admin/devices"), 401, "unauthorized");
      expectError(await http.get("/api/v1/admin/devices").set("Authorization", "Bearer wrong"), 401, "unauthorized");
    });

    it("rate-limits registration per device", async () => {
      const uuid = newUuid();
      let res!: request.Response;
      for (let i = 0; i < 11; i++) res = await http.post("/api/v1/devices/register").send(registerBody(uuid, "ZZZZ-ZZZZ"));
      expectError(res, 429, "rate_limited");
      assert.ok(res.body.error.retry_after_s >= 1);
      assert.equal(res.headers["retry-after"], String(res.body.error.retry_after_s));
    });

    it("never prints pairing codes or device tokens", async () => {
      const code = await newCode();
      const reg = await http.post("/api/v1/devices/register").send(registerBody(newUuid(), code));
      await http.post("/api/v1/devices/register").send(registerBody(newUuid(), code)); // used-code path
      const printed = output.join("");
      assert.ok(!printed.includes(code) && !printed.includes(code.replace("-", "")), "pairing code leaked to output");
      assert.ok(!printed.includes(reg.body.device_token), "device token leaked to output");
    });
  });
}
