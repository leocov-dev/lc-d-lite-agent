// Compiles every schema and checks examples/<schema path>/{valid,invalid}-*.json.
import { readFileSync, readdirSync, existsSync } from "node:fs";
import { join, relative, dirname } from "node:path";
import { fileURLToPath } from "node:url";
import Ajv2020 from "ajv/dist/2020.js";
import addFormats from "ajv-formats";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const schemaDir = join(root, "schemas");
const exampleDir = join(root, "examples");

const walk = (d) => readdirSync(d, { withFileTypes: true }).flatMap((e) =>
  e.isDirectory() ? walk(join(d, e.name)) : [join(d, e.name)]);

const ajv = new Ajv2020({ allErrors: true, strict: true, strictRequired: false }); // if/then "required" refers to top-level properties
addFormats(ajv);
const schemas = walk(schemaDir).filter((f) => f.endsWith(".schema.json"));
for (const f of schemas) ajv.addSchema(JSON.parse(readFileSync(f, "utf8")));

let failures = 0, checked = 0;
for (const f of schemas) {
  const schema = JSON.parse(readFileSync(f, "utf8"));
  const validate = ajv.getSchema(schema.$id);
  const rel = relative(schemaDir, f).replace(/\.schema\.json$/, "");
  const dir = join(exampleDir, rel);
  if (!existsSync(dir)) { if (rel !== "common") { console.log(`MISSING examples for ${rel}`); failures++; } continue; }
  for (const name of readdirSync(dir).filter((n) => n.endsWith(".json")).sort()) {
    const ok = validate(JSON.parse(readFileSync(join(dir, name), "utf8")));
    const want = name.startsWith("valid-");
    checked++;
    if (ok !== want) {
      failures++;
      console.log(`FAIL ${rel}/${name}: expected ${want ? "valid" : "invalid"}`);
      if (!ok) console.log("  ", ajv.errorsText(validate.errors));
    }
  }
}
console.log(`${schemas.length} schemas, ${checked} examples, ${failures} failures`);
process.exit(failures ? 1 : 0);
