import { readFileSync } from "node:fs";
import { createServer as createTcpServer, type AddressInfo, type Server } from "node:net";
import { createServer as createTlsServer } from "node:tls";
import { Logger } from "@nestjs/common";
import { Aedes, type AuthenticateError, type Client } from "aedes";
import type { BrokerHooks, DeviceBroker, PublishOptions } from "./broker.js";
import {
  canDevicePublish,
  canDeviceSubscribe,
  deviceTopic,
  isDeviceUuid,
  MAX_DEVICE_PAYLOAD_BYTES,
  parseDeviceTopic,
  type ServerTopic,
} from "./policy.js";

export interface AedesBrokerOptions {
  host: string;
  port: number;
  /** Direct TLS on the broker listener. Unset when a proxy terminates TLS (the usual setup). */
  tls?: { certFile: string; keyFile: string };
}

// MQTT 3.1.1 CONNACK return codes (aedes exports them as an ambient const enum).
const BAD_USERNAME_OR_PASSWORD = 4;
const SERVER_UNAVAILABLE = 3;

function authError(code: number, msg: string): AuthenticateError {
  return Object.assign(new Error(msg), { returnCode: code }) as AuthenticateError;
}

/**
 * Embedded broker: Aedes in the server process. In-memory persistence: retained
 * messages and QoS 1 queues live as long as the process. The server republishes
 * retained state from the database at startup, and devices fetch config over
 * HTTPS after every connect, so nothing is lost across restarts.
 */
export class AedesBroker implements DeviceBroker {
  readonly kind = "embedded";
  readonly ephemeral = true;
  private readonly log = new Logger("MqttBroker");
  private aedes?: Aedes;
  private server?: Server;

  constructor(private readonly opts: AedesBrokerOptions) {}

  /** Bound address, for tests that listen on port 0. */
  address(): AddressInfo | null {
    return (this.server?.address() as AddressInfo | null) ?? null;
  }

  async start(hooks: BrokerHooks): Promise<void> {
    const aedes = await Aedes.createBroker({
      // Devices use 60 s keep-alive; leave headroom but cap idle sockets.
      keepaliveLimit: 300,
      connectTimeout: 10_000,
      maxClientsIdLength: 36,

      authenticate: (client, username, password, done) => {
        // Client ID and username must both be the device UUID.
        if (!isDeviceUuid(username) || client.id !== username || !password?.length) {
          return done(authError(BAD_USERNAME_OR_PASSWORD, "bad credentials"), false);
        }
        hooks.verifyDevice(username, password.toString("utf8")).then(
          (ok) => done(ok ? null : authError(BAD_USERNAME_OR_PASSWORD, "bad credentials"), ok),
          () => done(authError(SERVER_UNAVAILABLE, "auth unavailable"), false),
        );
      },

      authorizePublish: (client, packet, cb) => {
        // client is null for the server's own in-process publishes.
        if (!client) return cb(null);
        // MQTT 3.1.1 has no publish NACK: a denied publish closes the connection.
        if (!canDevicePublish(client.id, packet.topic)) return cb(new Error("topic not allowed"));
        if (packet.payload.length > MAX_DEVICE_PAYLOAD_BYTES) return cb(new Error("payload too large"));
        // The last will is a device publish too: it goes through this hook.
        cb(null);
      },

      authorizeSubscribe: (client, sub, cb) => {
        // null subscription = SUBACK failure (0x80) for that topic, connection stays up.
        if (!canDeviceSubscribe(client.id, sub.topic)) return cb(null, null);
        cb(null, sub);
      },
    });

    aedes.on("clientReady", (client: Client) => this.track(hooks.onConnection(client.id, true)));
    aedes.on("clientDisconnect", (client: Client) => this.track(hooks.onConnection(client.id, false)));
    aedes.on("publish", (packet, client) => {
      // Only device-originated messages; the server's own publishes have no client.
      if (!client) return;
      const t = parseDeviceTopic(packet.topic);
      if (t && t.uuid === client.id) this.track(hooks.onDeviceMessage(t.uuid, t.sub, packet.payload as Buffer));
    });
    // Connection errors are normal (devices drop off Wi-Fi). Never log packets: they carry tokens.
    aedes.on("connectionError", () => {});
    aedes.on("clientError", () => {});

    const tls = this.opts.tls;
    const server = tls
      ? createTlsServer({ cert: readFileSync(tls.certFile), key: readFileSync(tls.keyFile) }, aedes.handle)
      : createTcpServer(aedes.handle);
    await new Promise<void>((resolve, reject) => {
      server.once("error", reject);
      server.listen(this.opts.port, this.opts.host, () => {
        server.off("error", reject);
        resolve();
      });
    });
    this.aedes = aedes;
    this.server = server;
    const a = this.address();
    this.log.log(`embedded broker on ${tls ? "mqtts" : "mqtt"}://${this.opts.host}:${a?.port}`);
  }

  async close(): Promise<void> {
    const { aedes, server } = this;
    this.aedes = undefined;
    this.server = undefined;
    if (server) {
      server.close();
    }
    if (aedes) await new Promise<void>((r) => aedes.close(() => r()));
  }

  publish(uuid: string, sub: ServerTopic, payload: object, opts: PublishOptions): Promise<void> {
    const aedes = this.aedes;
    if (!aedes) return Promise.reject(new Error("broker not running"));
    return new Promise((resolve, reject) =>
      aedes.publish(
        { cmd: "publish", topic: deviceTopic(uuid, sub), payload: Buffer.from(JSON.stringify(payload)), qos: opts.qos, retain: opts.retain, dup: false },
        (err) => (err ? reject(err) : resolve()),
      ),
    );
  }

  clearRetained(uuid: string, sub: ServerTopic): Promise<void> {
    const aedes = this.aedes;
    if (!aedes) return Promise.resolve();
    // An empty retained publish deletes the retained message (MQTT 3.1.1 §3.3.1.3).
    return new Promise((resolve, reject) =>
      aedes.publish(
        { cmd: "publish", topic: deviceTopic(uuid, sub), payload: Buffer.alloc(0), qos: 0, retain: true, dup: false },
        (err) => (err ? reject(err) : resolve()),
      ),
    );
  }

  async revokeDevice(uuid: string): Promise<void> {
    const client = this.client(uuid);
    if (client) await new Promise<void>((r) => client.close(() => r()));
  }

  isConnected(uuid: string): boolean {
    return !!this.client(uuid)?.connected;
  }

  private client(uuid: string): Client | undefined {
    // Aedes keeps live clients by ID; not in its typings.
    return (this.aedes as unknown as { clients?: Record<string, Client> } | undefined)?.clients?.[uuid];
  }

  private track(p: Promise<void>): void {
    p.catch((err: unknown) => this.log.error(`broker hook failed: ${err instanceof Error ? err.message : String(err)}`));
  }
}
