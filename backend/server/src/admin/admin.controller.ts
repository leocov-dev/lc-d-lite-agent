import { Body, CanActivate, Controller, ExecutionContext, Get, HttpCode, Inject, Injectable, Param, Post, UseGuards } from "@nestjs/common";
import type { Request } from "express";
import { APP_CONFIG, type AppConfig } from "../config.js";
import { ApiError } from "../common/api-error.js";
import { bearerToken, safeEqual } from "../common/credentials.js";
import { DevicesService } from "../devices/devices.service.js";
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

  @Post("devices/:uuid/revoke")
  @HttpCode(204)
  async revoke(@Param("uuid") uuid: string): Promise<void> {
    await this.devices.revoke(uuid);
  }
}
