import { Logger } from "@nestjs/common";
import { createApp } from "./app.js";
import { loadConfig } from "./config.js";

const cfg = loadConfig();
const app = await createApp(cfg);
await app.nest.listen(cfg.port);
new Logger("Main").log(
  `listening on ${cfg.tls ? "https" : "http"}://0.0.0.0:${cfg.port} (db: ${cfg.db.driver}, admin API: ${cfg.adminToken ? "on" : "off"})`,
);

for (const sig of ["SIGINT", "SIGTERM"] as const) {
  process.once(sig, () => void app.close().then(() => process.exit(0)));
}
