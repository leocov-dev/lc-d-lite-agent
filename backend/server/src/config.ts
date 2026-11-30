import { randomBytes } from "node:crypto";
import { fileURLToPath } from "node:url";

export type DbConfig =
  | { driver: "sqlite"; sqlitePath: string }
  | { driver: "postgres"; postgresUrl: string };

export interface AppConfig {
  port: number;
  /** Public HTTPS origin devices use, e.g. https://kiosk.example.com */
  publicBaseUrl: string;
  /** Broker URL handed to devices, e.g. mqtts://kiosk.example.com:8883 */
  mqttPublicUrl: string;
  db: DbConfig;
  /** HMAC key for pairing-code hashes. Rotating it invalidates outstanding codes. */
  pairingSecret: Buffer;
  /** Bearer token for /admin endpoints. Admin API disabled when unset. */
  adminToken?: string;
  pairingCodeTtlMinutes: number;
  /** Registration attempts per 15 min, per source IP and per device UUID. */
  registerLimit: { perIp: number; perDevice: number };
  defaultHeartbeatIntervalS: number;
  protocolSchemasDir: string;
  tls?: { certFile: string; keyFile: string };
  /** Broker the server runs or talks to. "none" disables MQTT (REST fallback only). */
  mqtt:
    | { broker: "embedded"; host: string; port: number; tls?: { certFile: string; keyFile: string } }
    | { broker: "none" };
}

export const APP_CONFIG = Symbol("APP_CONFIG");

const defaultSchemasDir = fileURLToPath(new URL("../../../../protocol/schemas/", import.meta.url));

function required(env: NodeJS.ProcessEnv, name: string): string {
  const v = env[name];
  if (!v) throw new Error(`${name} is required`);
  return v;
}

export function loadConfig(env: NodeJS.ProcessEnv = process.env): AppConfig {
  const driver = env.DB_DRIVER ?? "sqlite";
  let db: DbConfig;
  if (driver === "sqlite") db = { driver, sqlitePath: env.SQLITE_PATH ?? "data/lcdcr.sqlite" };
  else if (driver === "postgres") db = { driver, postgresUrl: required(env, "DATABASE_URL") };
  else throw new Error(`DB_DRIVER must be sqlite or postgres, got ${driver}`);

  let pairingSecret: Buffer;
  if (env.PAIRING_SECRET) pairingSecret = Buffer.from(env.PAIRING_SECRET, "utf8");
  else if (env.NODE_ENV === "production") throw new Error("PAIRING_SECRET is required in production");
  else {
    pairingSecret = randomBytes(32);
    console.warn("PAIRING_SECRET not set: using a random key. Pairing codes stop working after restart.");
  }

  const ttl = Number(env.PAIRING_CODE_TTL_MINUTES ?? 30);
  if (!(ttl >= 15 && ttl <= 30)) throw new Error("PAIRING_CODE_TTL_MINUTES must be 15-30");

  const brokerKind = env.MQTT_BROKER ?? "embedded";
  let mqtt: AppConfig["mqtt"];
  if (brokerKind === "none") mqtt = { broker: "none" };
  else if (brokerKind === "embedded") {
    mqtt = {
      broker: "embedded",
      host: env.MQTT_HOST ?? "0.0.0.0",
      port: Number(env.MQTT_PORT ?? 1883),
      tls: env.MQTT_TLS_CERT_FILE && env.MQTT_TLS_KEY_FILE ? { certFile: env.MQTT_TLS_CERT_FILE, keyFile: env.MQTT_TLS_KEY_FILE } : undefined,
    };
  } else throw new Error(`MQTT_BROKER must be embedded or none, got ${brokerKind}`);

  const tls = env.TLS_CERT_FILE && env.TLS_KEY_FILE ? { certFile: env.TLS_CERT_FILE, keyFile: env.TLS_KEY_FILE } : undefined;

  return {
    port: Number(env.PORT ?? 8080),
    publicBaseUrl: (env.PUBLIC_BASE_URL ?? "https://localhost:8443").replace(/\/+$/, ""),
    mqttPublicUrl: env.MQTT_PUBLIC_URL ?? "mqtts://localhost:8883",
    db,
    pairingSecret,
    adminToken: env.ADMIN_TOKEN || undefined,
    pairingCodeTtlMinutes: ttl,
    registerLimit: { perIp: Number(env.REGISTER_LIMIT_PER_IP ?? 20), perDevice: Number(env.REGISTER_LIMIT_PER_DEVICE ?? 10) },
    defaultHeartbeatIntervalS: Number(env.DEFAULT_HEARTBEAT_INTERVAL_S ?? 60),
    protocolSchemasDir: env.PROTOCOL_SCHEMAS_DIR ?? defaultSchemasDir,
    tls,
    mqtt,
  };
}
