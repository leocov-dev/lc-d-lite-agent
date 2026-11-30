import { mkdirSync } from "node:fs";
import { dirname } from "node:path";
import BetterSqlite3 from "better-sqlite3";
import { Kysely, PostgresDialect, SqliteDialect } from "kysely";
import pg from "pg";
import type { DbConfig } from "../config.js";
import type { Database } from "./schema.js";

export const DB = Symbol("DB");
export type Db = Kysely<Database>;

export function createDb(cfg: DbConfig): Db {
  if (cfg.driver === "sqlite") {
    if (cfg.sqlitePath !== ":memory:") mkdirSync(dirname(cfg.sqlitePath), { recursive: true });
    const sqlite = new BetterSqlite3(cfg.sqlitePath);
    sqlite.pragma("journal_mode = WAL");
    sqlite.pragma("foreign_keys = ON");
    sqlite.pragma("busy_timeout = 5000");
    return new Kysely<Database>({ dialect: new SqliteDialect({ database: sqlite }) });
  }
  return new Kysely<Database>({ dialect: new PostgresDialect({ pool: new pg.Pool({ connectionString: cfg.postgresUrl, max: 10 }) }) });
}
