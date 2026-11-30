import type { Kysely } from "kysely";
import { Migrator, type Migration, type MigrationProvider } from "kysely/migration";

// Migrations must run unchanged on SQLite and PostgreSQL. Use text/integer
// columns and the schema builder only. Never edit a shipped migration; add one.

const migrations: Record<string, Migration> = {
  "0001_initial": {
    async up(db: Kysely<any>) {
      await db.schema
        .createTable("groups")
        .addColumn("id", "text", (c) => c.primaryKey())
        .addColumn("name", "text", (c) => c.notNull().unique())
        .addColumn("created_at", "text", (c) => c.notNull())
        .execute();

      await db.schema
        .createTable("pairing_codes")
        .addColumn("id", "text", (c) => c.primaryKey())
        .addColumn("code_hash", "text", (c) => c.notNull().unique())
        .addColumn("group_id", "text", (c) => c.notNull().references("groups.id"))
        .addColumn("created_at", "text", (c) => c.notNull())
        .addColumn("expires_at", "text", (c) => c.notNull())
        .addColumn("used_at", "text")
        .addColumn("used_by_device_uuid", "text")
        .execute();

      await db.schema
        .createTable("devices")
        .addColumn("uuid", "text", (c) => c.primaryKey())
        .addColumn("group_id", "text", (c) => c.notNull().references("groups.id"))
        .addColumn("name", "text", (c) => c.notNull())
        .addColumn("hardware_model", "text", (c) => c.notNull())
        .addColumn("software_version", "text", (c) => c.notNull())
        .addColumn("capabilities_json", "text", (c) => c.notNull())
        .addColumn("token_hash", "text", (c) => c.notNull().unique())
        .addColumn("token_issued_at", "text", (c) => c.notNull())
        .addColumn("revoked_at", "text")
        .addColumn("config_version", "integer", (c) => c.notNull())
        .addColumn("heartbeat_interval_s", "integer", (c) => c.notNull())
        .addColumn("timezone", "text")
        .addColumn("rotation", "integer", (c) => c.notNull().defaultTo(0))
        .addColumn("registered_at", "text", (c) => c.notNull())
        .addColumn("last_seen_at", "text")
        .addColumn("last_heartbeat_json", "text")
        .execute();

      await db.schema
        .createTable("device_events")
        .addColumn("event_id", "text", (c) => c.primaryKey())
        .addColumn("device_uuid", "text", (c) => c.notNull().references("devices.uuid"))
        .addColumn("type", "text", (c) => c.notNull())
        .addColumn("severity", "text", (c) => c.notNull())
        .addColumn("occurred_at", "text", (c) => c.notNull())
        .addColumn("received_at", "text", (c) => c.notNull())
        .addColumn("message", "text")
        .addColumn("data_json", "text", (c) => c.notNull())
        .execute();
      await db.schema.createIndex("device_events_device_idx").on("device_events").columns(["device_uuid", "received_at"]).execute();
    },
  },
  "0002_device_connection": {
    async up(db: Kysely<any>) {
      // Broker connection state. 1 = connected now. status_changed_at = last online/offline transition.
      await db.schema.alterTable("devices").addColumn("online", "integer", (c) => c.notNull().defaultTo(0)).execute();
      await db.schema.alterTable("devices").addColumn("status_changed_at", "text").execute();
      // When desired config last changed. Sent as metadata.updated_at.
      await db.schema.alterTable("devices").addColumn("config_updated_at", "text").execute();
    },
  },
};

class InCodeProvider implements MigrationProvider {
  async getMigrations() {
    return migrations;
  }
}

export async function migrateToLatest(db: Kysely<any>): Promise<void> {
  const { error, results } = await new Migrator({ db, provider: new InCodeProvider() }).migrateToLatest();
  for (const r of results ?? []) if (r.status === "Error") console.error(`migration ${r.migrationName} failed`);
  if (error) throw error;
}
