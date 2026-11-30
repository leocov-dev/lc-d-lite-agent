import { Inject, Injectable, Logger } from "@nestjs/common";
import { APP_CONFIG, type AppConfig } from "../config.js";
import { ApiError } from "../common/api-error.js";
import { Clock } from "../common/clock.js";
import { generateDeviceToken, hashDeviceToken, hashPairingCode } from "../common/credentials.js";
import { RateLimiter } from "../common/rate-limiter.js";
import { DB, type Db } from "../db/database.js";
import type { DevicesTable } from "../db/schema.js";

// Shapes from protocol/schemas. Validation happens before these are used.
export interface RegisterRequest {
  device_uuid: string;
  device_name: string;
  hardware_model: string;
  software_version: string;
  capabilities: Record<string, unknown>;
  pairing_code: string;
}
export interface HeartbeatRequest {
  software_version: string;
  [k: string]: unknown;
}
export interface EventRequest {
  event_id: string;
  type: string;
  severity: string;
  occurred_at: string;
  message?: string;
  [k: string]: unknown;
}

export interface ConfigPatch {
  device_name?: string;
  heartbeat_interval_s?: number;
  timezone?: string | null;
  rotation?: number;
}

export type AuthedDevice = Pick<DevicesTable, "uuid" | "name" | "group_id">;

const RATE_WINDOW_MS = 15 * 60_000;

@Injectable()
export class DevicesService {
  private readonly log = new Logger("Devices");
  // Registration attempts, successful or not.
  private readonly perIp: RateLimiter;
  private readonly perDevice: RateLimiter;

  constructor(
    @Inject(DB) private readonly db: Db,
    @Inject(APP_CONFIG) private readonly cfg: AppConfig,
    private readonly clock: Clock,
  ) {
    this.perIp = new RateLimiter(clock, cfg.registerLimit.perIp, RATE_WINDOW_MS);
    this.perDevice = new RateLimiter(clock, cfg.registerLimit.perDevice, RATE_WINDOW_MS);
  }

  deviceConfig(d: DevicesTable) {
    const config: Record<string, unknown> = {
      config_version: d.config_version,
      device_name: d.name,
      heartbeat_interval_s: d.heartbeat_interval_s,
      display: { rotation: d.rotation },
    };
    if (d.timezone) config.timezone = d.timezone;
    return config;
  }

  async register(req: RegisterRequest, ip: string) {
    const wait = Math.max(this.perIp.hit(`ip:${ip}`), this.perDevice.hit(`dev:${req.device_uuid}`));
    if (wait) throw new ApiError(429, "rate_limited", `Too many attempts. Try again in ${wait} s.`, wait);

    const codeHash = hashPairingCode(this.cfg.pairingSecret, req.pairing_code);
    const token = generateDeviceToken();
    const now = this.clock.nowIso();

    const device = await this.db.transaction().execute(async (trx) => {
      const code = await trx.selectFrom("pairing_codes").selectAll().where("code_hash", "=", codeHash).executeTakeFirst();
      if (!code) throw new ApiError(403, "pairing_code_invalid", "Pairing code not recognised.");
      if (code.used_at) throw new ApiError(409, "pairing_code_used", "Pairing code already used. Get a new one.");
      if (code.expires_at <= now) throw new ApiError(410, "pairing_code_expired", "Pairing code expired. Get a new one.");

      const claimed = await trx
        .updateTable("pairing_codes")
        .set({ used_at: now, used_by_device_uuid: req.device_uuid })
        .where("id", "=", code.id)
        .where("used_at", "is", null)
        .executeTakeFirst();
      if (Number(claimed.numUpdatedRows) !== 1) throw new ApiError(409, "pairing_code_used", "Pairing code already used. Get a new one.");

      const fields = {
        group_id: code.group_id,
        name: req.device_name,
        hardware_model: req.hardware_model,
        software_version: req.software_version,
        capabilities_json: JSON.stringify(req.capabilities),
        // Replacing the hash revokes any previous token for this UUID.
        token_hash: hashDeviceToken(token),
        token_issued_at: now,
        revoked_at: null,
        last_seen_at: now,
        config_updated_at: now,
      };
      const existing = await trx.selectFrom("devices").select(["uuid", "config_version"]).where("uuid", "=", req.device_uuid).executeTakeFirst();
      if (existing) {
        await trx.updateTable("devices").set({ ...fields, config_version: existing.config_version + 1 }).where("uuid", "=", req.device_uuid).execute();
      } else {
        await trx
          .insertInto("devices")
          .values({
            uuid: req.device_uuid,
            ...fields,
            config_version: 1,
            heartbeat_interval_s: this.cfg.defaultHeartbeatIntervalS,
            timezone: null,
            rotation: 0,
            registered_at: now,
            last_heartbeat_json: null,
            online: 0,
            status_changed_at: null,
          })
          .execute();
      }
      return trx.selectFrom("devices").selectAll().where("uuid", "=", req.device_uuid).executeTakeFirstOrThrow();
    });

    this.log.log(`registered device ${device.uuid}`);
    return {
      device_uuid: device.uuid,
      device_token: token,
      api_base_url: `${this.cfg.publicBaseUrl}/api/v1`,
      mqtt: {
        url: this.cfg.mqttPublicUrl,
        username: device.uuid,
        client_id: device.uuid,
        topic_prefix: `kiosk/${device.uuid}`,
      },
      config: this.deviceConfig(device),
      server_time: this.clock.nowIso(),
    };
  }

  /** Resolves a bearer token to a device. Unknown token: unauthorized. Revoked: device_revoked. */
  async authenticate(token: string): Promise<AuthedDevice> {
    const d = await this.db
      .selectFrom("devices")
      .select(["uuid", "name", "group_id", "revoked_at"])
      .where("token_hash", "=", hashDeviceToken(token))
      .executeTakeFirst();
    if (!d) throw new ApiError(401, "unauthorized", "Unknown device token.");
    if (d.revoked_at) throw new ApiError(401, "device_revoked", "Device credentials revoked. Re-commission the device.");
    return { uuid: d.uuid, name: d.name, group_id: d.group_id };
  }

  async getConfig(uuid: string) {
    const now = this.clock.nowIso();
    await this.db.updateTable("devices").set({ last_seen_at: now }).where("uuid", "=", uuid).execute();
    const d = await this.db.selectFrom("devices").selectAll().where("uuid", "=", uuid).executeTakeFirstOrThrow();
    // No content pipeline yet: "image" is omitted until Phase 5.
    return { config: this.deviceConfig(d), server_time: now };
  }

  async heartbeat(uuid: string, hb: HeartbeatRequest): Promise<void> {
    await this.db
      .updateTable("devices")
      .set({ last_seen_at: this.clock.nowIso(), software_version: hb.software_version, last_heartbeat_json: JSON.stringify(hb) })
      .where("uuid", "=", uuid)
      .execute();
  }

  /** Idempotent on event_id so device retries do not duplicate. */
  async recordEvent(uuid: string, ev: EventRequest): Promise<void> {
    const now = this.clock.nowIso();
    await this.db
      .insertInto("device_events")
      .values({
        event_id: ev.event_id,
        device_uuid: uuid,
        type: ev.type,
        severity: ev.severity,
        occurred_at: ev.occurred_at,
        received_at: now,
        message: ev.message ?? null,
        data_json: JSON.stringify(ev),
      })
      .onConflict((oc) => oc.column("event_id").doNothing())
      .execute();
    await this.db.updateTable("devices").set({ last_seen_at: now }).where("uuid", "=", uuid).execute();
  }

  async list() {
    const rows = await this.db
      .selectFrom("devices")
      .innerJoin("groups", "groups.id", "devices.group_id")
      .select([
        "devices.uuid",
        "devices.name",
        "groups.name as group",
        "devices.hardware_model",
        "devices.software_version",
        "devices.config_version",
        "devices.registered_at",
        "devices.last_seen_at",
        "devices.revoked_at",
        "devices.online",
        "devices.status_changed_at",
      ])
      .orderBy("devices.registered_at")
      .execute();
    return rows.map((r) => ({ ...r, online: r.online === 1 }));
  }

  /** Admin detail view: status, desired config, last heartbeat, recent events. */
  async detail(uuid: string, eventLimit = 20) {
    const d = await this.db
      .selectFrom("devices")
      .innerJoin("groups", "groups.id", "devices.group_id")
      .selectAll("devices")
      .select("groups.name as group")
      .where("devices.uuid", "=", uuid)
      .executeTakeFirst();
    if (!d) throw new ApiError(404, "not_found", "Device not found.");
    const events = await this.db
      .selectFrom("device_events")
      .select(["event_id", "type", "severity", "occurred_at", "received_at", "message", "data_json"])
      .where("device_uuid", "=", uuid)
      .orderBy("received_at", "desc")
      .limit(eventLimit)
      .execute();
    return {
      uuid: d.uuid,
      name: d.name,
      group: d.group,
      hardware_model: d.hardware_model,
      software_version: d.software_version,
      capabilities: JSON.parse(d.capabilities_json),
      registered_at: d.registered_at,
      revoked_at: d.revoked_at,
      online: d.online === 1,
      status_changed_at: d.status_changed_at,
      last_seen_at: d.last_seen_at,
      last_heartbeat: d.last_heartbeat_json ? JSON.parse(d.last_heartbeat_json) : null,
      config: this.deviceConfig(d),
      config_updated_at: d.config_updated_at,
      events: events.map(({ data_json, ...e }) => ({ ...e, data: JSON.parse(data_json) })),
    };
  }

  /** Changes desired config and bumps config_version. Returns the new config. */
  async updateConfig(uuid: string, patch: ConfigPatch) {
    const now = this.clock.nowIso();
    return this.db.transaction().execute(async (trx) => {
      const d = await trx.selectFrom("devices").selectAll().where("uuid", "=", uuid).executeTakeFirst();
      if (!d) throw new ApiError(404, "not_found", "Device not found.");
      const set: Partial<DevicesTable> = { config_version: d.config_version + 1, config_updated_at: now };
      if (patch.device_name !== undefined) set.name = patch.device_name;
      if (patch.heartbeat_interval_s !== undefined) set.heartbeat_interval_s = patch.heartbeat_interval_s;
      if (patch.timezone !== undefined) set.timezone = patch.timezone;
      if (patch.rotation !== undefined) set.rotation = patch.rotation;
      await trx.updateTable("devices").set(set).where("uuid", "=", uuid).execute();
      const updated = { ...d, ...set } as DevicesTable;
      return { config: this.deviceConfig(updated), updated_at: now };
    });
  }

  /** MQTT auth: token must belong to this UUID and not be revoked. */
  async verifyToken(uuid: string, token: string): Promise<boolean> {
    const d = await this.db
      .selectFrom("devices")
      .select(["uuid", "revoked_at"])
      .where("token_hash", "=", hashDeviceToken(token))
      .executeTakeFirst();
    return !!d && d.uuid === uuid && !d.revoked_at;
  }

  async get(uuid: string): Promise<DevicesTable | undefined> {
    return this.db.selectFrom("devices").selectAll().where("uuid", "=", uuid).executeTakeFirst();
  }

  /** Unrevoked devices, for republishing retained state at startup. */
  async listActive(): Promise<Pick<DevicesTable, "uuid" | "config_version" | "config_updated_at" | "registered_at">[]> {
    return this.db
      .selectFrom("devices")
      .select(["uuid", "config_version", "config_updated_at", "registered_at"])
      .where("revoked_at", "is", null)
      .execute();
  }

  /** Records a connection transition. No-op when the state is unchanged, so status_changed_at stays the transition time. */
  async setOnline(uuid: string, online: boolean, softwareVersion?: string): Promise<void> {
    const now = this.clock.nowIso();
    const set: Partial<DevicesTable> = { online: online ? 1 : 0, status_changed_at: now };
    if (online) set.last_seen_at = now;
    await this.db.updateTable("devices").set(set).where("uuid", "=", uuid).where("online", "!=", online ? 1 : 0).execute();
    if (softwareVersion) await this.db.updateTable("devices").set({ software_version: softwareVersion }).where("uuid", "=", uuid).execute();
  }

  /** Embedded broker restarted with the server: no session survived. */
  async markAllOffline(): Promise<void> {
    await this.db.updateTable("devices").set({ online: 0, status_changed_at: this.clock.nowIso() }).where("online", "=", 1).execute();
  }

  /** Removes the device and its events. Its token stops working (the hash is gone). */
  async delete(uuid: string): Promise<void> {
    const found = await this.db.transaction().execute(async (trx) => {
      await trx.deleteFrom("device_events").where("device_uuid", "=", uuid).execute();
      const res = await trx.deleteFrom("devices").where("uuid", "=", uuid).executeTakeFirst();
      return Number(res.numDeletedRows) === 1;
    });
    if (!found) throw new ApiError(404, "not_found", "Device not found.");
    this.log.log(`deleted device ${uuid}`);
  }

  async revoke(uuid: string): Promise<void> {
    const res = await this.db.updateTable("devices").set({ revoked_at: this.clock.nowIso() }).where("uuid", "=", uuid).executeTakeFirst();
    if (Number(res.numUpdatedRows) !== 1) throw new ApiError(404, "not_found", "Device not found.");
    this.log.log(`revoked device ${uuid}`);
  }
}
