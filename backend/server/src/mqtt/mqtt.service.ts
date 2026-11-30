import { randomUUID } from "node:crypto";
import { Inject, Injectable, Logger, Optional, type OnApplicationBootstrap, type OnApplicationShutdown } from "@nestjs/common";
import { ApiError } from "../common/api-error.js";
import { Clock } from "../common/clock.js";
import { DevicesService, type EventRequest, type HeartbeatRequest } from "../devices/devices.service.js";
import { SchemaValidator } from "../protocol/schema-validator.js";
import { DEVICE_BROKER, type BrokerHooks, type DeviceBroker } from "./broker.js";
import type { DeviceTopic } from "./policy.js";

export const COMMAND_TYPES = ["restart", "refresh", "reregister", "identify"] as const;
export type CommandType = (typeof COMMAND_TYPES)[number];

const PAYLOAD_SCHEMA: Record<DeviceTopic, string> = {
  status: "mqtt/status",
  heartbeat: "rest/heartbeat.request",
  events: "rest/event.request",
};

/**
 * Glue between the broker and the device registry: authenticates devices,
 * records status, heartbeats and events, and publishes server -> device
 * messages. Broker-agnostic; the broker comes in through DEVICE_BROKER.
 */
@Injectable()
export class MqttService implements BrokerHooks, OnApplicationBootstrap, OnApplicationShutdown {
  private readonly log = new Logger("Mqtt");
  /** Per-device queue so async DB writes apply in arrival order (e.g. last will, then reconnect). */
  private readonly queues = new Map<string, Promise<void>>();

  constructor(
    @Inject(DevicesService) private readonly devices: DevicesService,
    @Inject(SchemaValidator) private readonly schemas: SchemaValidator,
    @Inject(Clock) private readonly clock: Clock,
    @Optional() @Inject(DEVICE_BROKER) private readonly broker: DeviceBroker | null,
  ) {}

  get enabled(): boolean {
    return !!this.broker;
  }

  async onApplicationBootstrap(): Promise<void> {
    if (!this.broker) return;
    if (this.broker.ephemeral) await this.devices.markAllOffline();
    await this.broker.start(this);
    // Retained state lives in broker memory: rebuild it from the database.
    for (const d of await this.devices.listActive()) {
      await this.publishMetadata(d.uuid, d.config_version, d.config_updated_at ?? d.registered_at);
    }
  }

  async onApplicationShutdown(): Promise<void> {
    await this.broker?.close();
    await Promise.allSettled(this.queues.values());
  }

  // --- BrokerHooks ---

  verifyDevice(uuid: string, token: string): Promise<boolean> {
    return this.devices.verifyToken(uuid, token);
  }

  onConnection(uuid: string, connected: boolean): Promise<void> {
    return this.enqueue(uuid, () => this.devices.setOnline(uuid, connected));
  }

  onDeviceMessage(uuid: string, sub: DeviceTopic, payload: Buffer): Promise<void> {
    return this.enqueue(uuid, async () => {
      let msg: unknown;
      try {
        msg = JSON.parse(payload.toString("utf8"));
      } catch {
        this.log.warn(`device ${uuid}: ${sub} payload is not JSON`);
        return;
      }
      const err = this.schemas.check(PAYLOAD_SCHEMA[sub], msg);
      if (err) {
        // Schema errors name paths and rules only, never values.
        this.log.warn(`device ${uuid}: invalid ${sub}: ${err}`);
        return;
      }
      if (sub === "status") {
        const st = msg as { state: "online" | "offline"; software_version?: string };
        // A last will can land after the device already reconnected. The live session wins.
        if (st.state === "offline" && this.broker?.isConnected(uuid)) return;
        await this.devices.setOnline(uuid, st.state === "online", st.software_version);
      } else if (sub === "heartbeat") {
        await this.devices.heartbeat(uuid, msg as HeartbeatRequest);
      } else {
        await this.devices.recordEvent(uuid, msg as EventRequest);
      }
    });
  }

  // --- server -> device ---

  /** Retained, so a reconnecting device sees the latest config_version without replay. */
  async publishMetadata(uuid: string, configVersion: number, updatedAt: string): Promise<void> {
    if (!this.broker) return;
    await this.broker.publish(uuid, "metadata", { config_version: configVersion, updated_at: updatedAt }, { qos: 1, retain: true });
  }

  async sendCommand(uuid: string, type: CommandType, params: Record<string, unknown> | undefined, ttlS: number) {
    if (!this.broker) throw new ApiError(503, "server_error", "MQTT is disabled on this server.");
    const d = await this.devices.get(uuid);
    if (!d) throw new ApiError(404, "not_found", "Device not found.");
    if (d.revoked_at) throw new ApiError(409, "device_revoked", "Device is revoked.");
    const now = this.clock.now();
    const command: Record<string, unknown> = {
      command_id: randomUUID(),
      type,
      issued_at: now.toISOString(),
      expires_at: new Date(now.getTime() + ttlS * 1000).toISOString(),
    };
    if (params) command.params = params;
    const err = this.schemas.check("mqtt/command", command);
    if (err) throw new ApiError(400, "validation_failed", err);
    // QoS 1, not retained: queued for a briefly offline device (persistent session), dropped by it once expired.
    await this.broker.publish(uuid, "commands", command, { qos: 1, retain: false });
    this.log.log(`command ${type} sent to device ${uuid}`);
    return command;
  }

  /** Called after (re-)registration: the old token is dead, so drop its session, then announce the new config. */
  async deviceRegistered(uuid: string): Promise<void> {
    if (!this.broker) return;
    await this.broker.revokeDevice(uuid);
    const d = await this.devices.get(uuid);
    if (d) await this.publishMetadata(uuid, d.config_version, d.config_updated_at ?? d.registered_at);
  }

  async deviceRevoked(uuid: string): Promise<void> {
    await this.broker?.revokeDevice(uuid);
  }

  /** After deletion: drop the session and the retained state, so nothing is left for the UUID. */
  async deviceDeleted(uuid: string): Promise<void> {
    if (!this.broker) return;
    await this.broker.revokeDevice(uuid);
    await this.broker.clearRetained(uuid, "metadata");
    await this.broker.clearRetained(uuid, "image/available");
  }

  private enqueue(uuid: string, fn: () => Promise<void>): Promise<void> {
    const next = (this.queues.get(uuid) ?? Promise.resolve()).then(fn, fn);
    const tail = next.catch(() => {});
    this.queues.set(uuid, tail);
    void tail.then(() => {
      if (this.queues.get(uuid) === tail) this.queues.delete(uuid);
    });
    return next;
  }
}
