import "reflect-metadata";
import { readFileSync } from "node:fs";
import { Controller, Get, Module, type DynamicModule, type INestApplication, type LoggerService } from "@nestjs/common";
import { NestFactory } from "@nestjs/core";
import type { NestExpressApplication } from "@nestjs/platform-express";
import { AdminController, AdminGuard } from "./admin/admin.controller.js";
import { ApiErrorFilter } from "./common/api-error.js";
import { Clock } from "./common/clock.js";
import { APP_CONFIG, type AppConfig } from "./config.js";
import { createDb, DB, type Db } from "./db/database.js";
import { migrateToLatest } from "./db/migrations.js";
import { DeviceAuthGuard, DevicesController } from "./devices/devices.controller.js";
import { DevicesService } from "./devices/devices.service.js";
import { DEFAULT_GROUP, PairingService } from "./pairing/pairing.service.js";
import { SchemaValidator } from "./protocol/schema-validator.js";

@Controller("health")
class HealthController {
  @Get()
  health() {
    return { status: "ok" };
  }
}

@Module({})
class AppModule {
  static create(cfg: AppConfig, db: Db, clock: Clock): DynamicModule {
    return {
      module: AppModule,
      controllers: [HealthController, DevicesController, AdminController],
      providers: [
        { provide: APP_CONFIG, useValue: cfg },
        { provide: DB, useValue: db },
        { provide: Clock, useValue: clock },
        { provide: SchemaValidator, useValue: new SchemaValidator(cfg.protocolSchemasDir) },
        DevicesService,
        PairingService,
        DeviceAuthGuard,
        AdminGuard,
      ],
    };
  }
}

export interface App {
  nest: INestApplication;
  db: Db;
  clock: Clock;
  close(): Promise<void>;
}

/** Builds the app (migrations included) without listening. Used by main.ts and tests. */
export async function createApp(cfg: AppConfig, opts: { clock?: Clock; logger?: LoggerService | false } = {}): Promise<App> {
  const db = createDb(cfg.db);
  await migrateToLatest(db);
  const clock = opts.clock ?? new Clock();

  const nest = await NestFactory.create<NestExpressApplication>(AppModule.create(cfg, db, clock), {
    logger: opts.logger ?? ["log", "warn", "error"],
    httpsOptions: cfg.tls ? { cert: readFileSync(cfg.tls.certFile), key: readFileSync(cfg.tls.keyFile) } : undefined,
  });
  if (process.env.TRUST_PROXY) nest.set("trust proxy", process.env.TRUST_PROXY === "true" ? true : process.env.TRUST_PROXY);
  nest.disable("x-powered-by");
  nest.setGlobalPrefix("api/v1");
  nest.useGlobalFilters(new ApiErrorFilter());
  await nest.get(PairingService).ensureGroup(DEFAULT_GROUP);
  await nest.init();

  return {
    nest,
    db,
    clock,
    async close() {
      await nest.close();
      await db.destroy();
    },
  };
}
