// Finishes the OpenAPI file that TypeSpec wrote, and refuses patterns that
// generate wrong Go code. Run by `make generate`.
import { readFileSync, writeFileSync } from "node:fs";

const source = readFileSync("tsp-output/openapi.yaml", "utf8");

// `extends` becomes allOf. Together with closed schemas, inherited fields then
// lose their type in Go.
if (/^\s*(- )?allOf:/m.test(source)) {
  console.error(
    "error: the API contract contains allOf.\n" +
      "Combine models with spread (`model B { ...A; }`), not with `extends`.",
  );
  process.exit(1);
}

// TypeSpec closes a model with `not: {}`, which the Go tools do not understand.
// Without this step, unknown request fields would be accepted silently.
const closed = source.replace(/additionalProperties:\n\s+not: \{\}/g, "additionalProperties: false");

writeFileSync("openapi.yaml", "# GENERATED from spec/*.tsp by `make generate`. Do not edit.\n" + closed);
