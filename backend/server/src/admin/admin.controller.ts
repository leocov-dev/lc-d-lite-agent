import { Body, CanActivate, Controller, Delete, ExecutionContext, Get, HttpCode, Inject, Injectable, Param, Patch, Post, UseGuards } from "@nestjs/common";
import type { Request } from "express";
import { APP_CONFIG, type AppConfig } from "../config.js";
import { ApiError } from "../common/api-error.js";
import { bearerToken, safeEqual } from "../common/credentials.js";
import { DevicesService, type ConfigPatch } from "../devices/devices.service.js";
import { COMMAND_TYPES, MqttService, type CommandType } from "../mqtt/mqtt.service.js";
import { SchemaValidator } from "../protocol/schema-validator.js";
import { DEFAULT_GROUP, PairingService } from "../pairing/pairing.service.js";

/** Interim admin auth: one shared ADMIN_TOKEN. Replaced by real admin accounts with the admin UI. */
@Injectable()
export class AdminGuard implements CanActivate {
  constructor(@Inject(APP_CONFIG) private readonly cfg: AppConfig) {}

  canActivate(ctx: ExecutionContext): boolean {
    const token = bearerToken(ctx.switchToHttp().getRequest<Request>().headers.authorization);
    if (!this.cfg.adminToken || !token || !safeEqual(token, this.cfg.adminToken)) {
      throw new ApiError(401, "unauthorized", "Admin token required.");
    }
    return true;
  }
}

@Controller("admin")
@UseGuards(AdminGuard)
export class AdminController {
  constructor(
    @Inject(PairingService) private readonly pairing: PairingService,
    @Inject(DevicesService) private readonly devices: DevicesService,
    @Inject(MqttService) private readonly mqtt: MqttService,
    @Inject(SchemaValidator) private readonly schemas: SchemaValidator,
  ) {}

  @Post("pairing-codes")
  @HttpCode(201)
  createPairingCode(@Body() body: { group?: unknown; ttl_minutes?: unknown } | undefined) {
    const group = body?.group ?? DEFAULT_GROUP;
    if (typeof group !== "string" || !/^[\w .-]{1,64}$/.test(group)) throw new ApiError(400, "validation_failed", "group must be 1-64 word characters");
    const ttl = body?.ttl_minutes;
    if (ttl !== undefined && !(Number.isInteger(ttl) && (ttl as number) >= 15 && (ttl as number) <= 30)) {
      throw new ApiError(400, "validation_failed", "ttl_minutes must be an integer 15-30");
    }
    return this.pairing.createCode(group, ttl as number | undefined);
  }

  @Get("devices")
  listDevices() {
    return this.devices.list();
  }

  @Get("devices/:uuid")
  device(@Param("uuid") uuid: string) {
    return this.devices.detail(uuid);
  }

  /** Removes the device, its events and its retained MQTT state. Re-commissioning creates it again. */
  @Delete("devices/:uuid")
  @HttpCode(204)
  async deleteDevice(@Param("uuid") uuid: string): Promise<void> {
    await this.devices.delete(uuid);
    await this.mqtt.deviceDeleted(uuid);
  }

  @Post("devices/:uuid/revoke")
  @HttpCode(204)
  async revoke(@Param("uuid") uuid: string): Promise<void> {
    await this.devices.revoke(uuid);
    await this.mqtt.deviceRevoked(uuid);
  }

  /** Body: { type, params?, ttl_s? (10-86400, default 300) }. Sent over MQTT; the device acks through events. */
  @Post("devices/:uuid/commands")
  @HttpCode(202)
  sendCommand(@Param("uuid") uuid: string, @Body() body: { type?: unknown; params?: unknown; ttl_s?: unknown } | undefined) {
    const type = body?.type;
    if (typeof type !== "string" || !(COMMAND_TYPES as readonly string[]).includes(type)) {
      throw new ApiError(400, "validation_failed", `type must be one of ${COMMAND_TYPES.join(", ")}`);
    }
    const ttl = body?.ttl_s ?? 300;
    if (!(Number.isInteger(ttl) && (ttl as number) >= 10 && (ttl as number) <= 86_400)) {
      throw new ApiError(400, "validation_failed", "ttl_s must be an integer 10-86400");
    }
    const params = body?.params;
    if (params !== undefined && (typeof params !== "object" || params === null || Array.isArray(params))) {
      throw new ApiError(400, "validation_failed", "params must be an object");
    }
    return this.mqtt.sendCommand(uuid, type as CommandType, params as Record<string, unknown> | undefined, ttl as number);
  }

  /** Body: any of { device_name, heartbeat_interval_s, timezone (null clears), rotation }. Bumps config_version and notifies the device. */
  @Patch("devices/:uuid/config")
  async updateConfig(@Param("uuid") uuid: string, @Body() body: Record<string, unknown> | undefined) {
    const allowed = ["device_name", "heartbeat_interval_s", "timezone", "rotation"];
    const keys = Object.keys(body ?? {});
    if (!keys.length || keys.some((k) => !allowed.includes(k))) {
      throw new ApiError(400, "validation_failed", `body must set some of ${allowed.join(", ")}`);
    }
    const patch = body as ConfigPatch;
    const d = await this.devices.get(uuid);
    if (!d) throw new ApiError(404, "not_found", "Device not found.");
    // Validate the resulting config against the protocol before saving.
    const preview = this.devices.deviceConfig({
      ...d,
      config_version: d.config_version + 1,
      ...(patch.device_name !== undefined && { name: patch.device_name }),
      ...(patch.heartbeat_interval_s !== undefined && { heartbeat_interval_s: patch.heartbeat_interval_s }),
      ...(patch.timezone !== undefined && { timezone: patch.timezone }),
      ...(patch.rotation !== undefined && { rotation: patch.rotation }),
    });
    this.schemas.assert("common#/$defs/device_config", preview);
    const res = await this.devices.updateConfig(uuid, patch);
    await this.mqtt.publishMetadata(uuid, res.config.config_version as number, res.updated_at);
    return res;
  }
}
