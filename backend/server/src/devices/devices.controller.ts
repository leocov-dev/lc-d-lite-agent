import { Body, CanActivate, Controller, ExecutionContext, Get, HttpCode, Inject, Injectable, Post, Req, UseGuards } from "@nestjs/common";
import type { Request } from "express";
import { ApiError } from "../common/api-error.js";
import { bearerToken } from "../common/credentials.js";
import { MqttService } from "../mqtt/mqtt.service.js";
import { SchemaValidator } from "../protocol/schema-validator.js";
import { DevicesService, type AuthedDevice, type EventRequest, type HeartbeatRequest, type RegisterRequest } from "./devices.service.js";

type DeviceRequest = Request & { device?: AuthedDevice };

@Injectable()
export class DeviceAuthGuard implements CanActivate {
  constructor(@Inject(DevicesService) private readonly devices: DevicesService) {}

  async canActivate(ctx: ExecutionContext): Promise<boolean> {
    const req = ctx.switchToHttp().getRequest<DeviceRequest>();
    const token = bearerToken(req.headers.authorization);
    if (!token) throw new ApiError(401, "unauthorized", "Missing device token.");
    req.device = await this.devices.authenticate(token);
    return true;
  }
}

@Controller("devices")
export class DevicesController {
  constructor(
    @Inject(DevicesService) private readonly devices: DevicesService,
    @Inject(SchemaValidator) private readonly schemas: SchemaValidator,
    @Inject(MqttService) private readonly mqtt: MqttService,
  ) {}

  @Post("register")
  @HttpCode(201)
  async register(@Body() body: unknown, @Req() req: Request) {
    const r = this.schemas.assert<RegisterRequest>("rest/register.request", body);
    const res = await this.devices.register(r, req.ip ?? "unknown");
    await this.mqtt.deviceRegistered(res.device_uuid);
    return res;
  }

  @Get("config")
  @UseGuards(DeviceAuthGuard)
  config(@Req() req: DeviceRequest) {
    return this.devices.getConfig(req.device!.uuid);
  }

  @Post("heartbeat")
  @HttpCode(204)
  @UseGuards(DeviceAuthGuard)
  async heartbeat(@Body() body: unknown, @Req() req: DeviceRequest): Promise<void> {
    await this.devices.heartbeat(req.device!.uuid, this.schemas.assert<HeartbeatRequest>("rest/heartbeat.request", body));
  }

  @Post("events")
  @HttpCode(202)
  @UseGuards(DeviceAuthGuard)
  async events(@Body() body: unknown, @Req() req: DeviceRequest): Promise<void> {
    await this.devices.recordEvent(req.device!.uuid, this.schemas.assert<EventRequest>("rest/event.request", body));
  }
}
