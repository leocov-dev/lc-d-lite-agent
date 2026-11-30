import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { Ajv2020 } from "ajv/dist/2020.js";
import addFormatsModule from "ajv-formats";
import type { ValidateFunction } from "ajv";
import { ApiError } from "../common/api-error.js";

const ID_BASE = "https://lcdcr.invalid/protocol/v1/";
// ajv-formats is CJS; under NodeNext the callable may sit on .default.
type AddFormats = (ajv: Ajv2020) => Ajv2020;
const addFormats: AddFormats =
  ((addFormatsModule as unknown as { default?: AddFormats }).default ?? (addFormatsModule as unknown as AddFormats));

/** Loads protocol/schemas and validates payloads against them by relative name, e.g. "rest/register.request". */
export class SchemaValidator {
  private readonly ajv = new Ajv2020({ allErrors: true, strict: true, strictRequired: false });

  constructor(schemasDir: string) {
    addFormats(this.ajv);
    const walk = (d: string): string[] =>
      readdirSync(d, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? walk(join(d, e.name)) : [join(d, e.name)]));
    const files = walk(schemasDir).filter((f) => f.endsWith(".schema.json"));
    if (!files.length) throw new Error(`no protocol schemas found in ${schemasDir}`);
    for (const f of files) this.ajv.addSchema(JSON.parse(readFileSync(f, "utf8")));
  }

  /** name is e.g. "rest/register.request", or "common#/$defs/device_config" for a definition. */
  private get(name: string): ValidateFunction {
    const [file, frag] = name.split("#");
    const v = this.ajv.getSchema(`${ID_BASE}${file}.schema.json${frag ? `#${frag}` : ""}`);
    if (!v) throw new Error(`unknown schema ${name}`);
    return v;
  }

  /** Returns null when valid, otherwise a short error text (paths and rules only, never values). */
  check(name: string, data: unknown): string | null {
    const v = this.get(name);
    if (v(data)) return null;
    return (v.errors ?? []).slice(0, 5).map((e) => `${e.instancePath || "/"} ${e.message}`).join("; ");
  }

  /** Throws a protocol validation_failed error for request bodies. */
  assert<T>(name: string, data: unknown): T {
    const err = this.check(name, data);
    if (err) throw new ApiError(400, "validation_failed", err);
    return data as T;
  }
}
