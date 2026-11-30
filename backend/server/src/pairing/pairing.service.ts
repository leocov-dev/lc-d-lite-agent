import { randomUUID } from "node:crypto";
import { Inject, Injectable } from "@nestjs/common";
import { APP_CONFIG, type AppConfig } from "../config.js";
import { Clock } from "../common/clock.js";
import { generatePairingCode, hashPairingCode } from "../common/credentials.js";
import { DB, type Db } from "../db/database.js";

export const DEFAULT_GROUP = "default";

@Injectable()
export class PairingService {
  constructor(
    @Inject(DB) private readonly db: Db,
    @Inject(APP_CONFIG) private readonly cfg: AppConfig,
    private readonly clock: Clock,
  ) {}

  async ensureGroup(name: string): Promise<string> {
    const existing = await this.db.selectFrom("groups").select("id").where("name", "=", name).executeTakeFirst();
    if (existing) return existing.id;
    const id = randomUUID();
    await this.db
      .insertInto("groups")
      .values({ id, name, created_at: this.clock.nowIso() })
      .onConflict((oc) => oc.column("name").doNothing())
      .execute();
    const row = await this.db.selectFrom("groups").select("id").where("name", "=", name).executeTakeFirstOrThrow();
    return row.id;
  }

  /** Issues a single-use code. The plain code is returned once and never stored or logged. */
  async createCode(groupName = DEFAULT_GROUP, ttlMinutes = this.cfg.pairingCodeTtlMinutes) {
    const groupId = await this.ensureGroup(groupName);
    const now = this.clock.now();
    const expires = new Date(now.getTime() + ttlMinutes * 60_000);
    // Retry on the (very unlikely) hash collision with an existing code.
    for (let attempt = 0; attempt < 5; attempt++) {
      const code = generatePairingCode();
      const res = await this.db
        .insertInto("pairing_codes")
        .values({
          id: randomUUID(),
          code_hash: hashPairingCode(this.cfg.pairingSecret, code),
          group_id: groupId,
          created_at: now.toISOString(),
          expires_at: expires.toISOString(),
          used_at: null,
          used_by_device_uuid: null,
        })
        .onConflict((oc) => oc.column("code_hash").doNothing())
        .executeTakeFirst();
      if (Number(res.numInsertedOrUpdatedRows ?? 0) === 1) return { code, group: groupName, expires_at: expires.toISOString() };
    }
    throw new Error("could not allocate a unique pairing code");
  }
}
