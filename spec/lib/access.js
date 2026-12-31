import { createTypeSpecLibrary, getFormat, getMaxLength, getPattern, setTypeSpecNamespace } from "@typespec/compiler";
import { getAllHttpServices } from "@typespec/http";
import { setExtension } from "@typespec/openapi";

export const $lib = createTypeSpecLibrary({
  name: "app",
  diagnostics: {
    "missing-max-length": {
      severity: "error",
      messages: { default: "Clients can send endless text here. Add @maxLength(...) or @format(...)." },
    },
    "missing-access": {
      severity: "error",
      messages: {
        default:
          "This operation does not say who may call it. Add @access(Access.member) for the data of a team, or another level of spec/lib/access.tsp.",
      },
    },
    "team-access": {
      severity: "error",
      messages: {
        default:
          "The levels member, manager and owner need {teamId} in the address, and an address with {teamId} needs one of them.",
      },
    },
  },
});

const accessKey = Symbol.for("app.access");

export function $access(context, operation, level) {
  const name = level.value?.name ?? level.name;
  context.program.stateMap(accessKey).set(operation, name);
  setExtension(context.program, operation, "x-access", name);
}

export function $needs(context, operation, what) {
  setExtension(context.program, operation, "x-needs", what.value?.name ?? what.name);
}

export function $onValidate(program) {
  const [services] = getAllHttpServices(program);
  for (const service of services) {
    for (const { operation, parameters, path } of service.operations) {
      checkText(program, parameters.parameters.map(({ param }) => param));
      checkText(program, [parameters.body?.type]);
      const level = program.stateMap(accessKey).get(operation);
      if (!level) {
        $lib.reportDiagnostic(program, { code: "missing-access", target: operation });
      } else if (["member", "manager", "owner"].includes(level) !== `${path}/`.startsWith("/api/v1/teams/{teamId}/")) {
        $lib.reportDiagnostic(program, { code: "team-access", target: operation });
      }
    }
  }
}

// Checks the text in what a client sends, also inside lists and other models.
function checkText(program, types, seen = new Set()) {
  for (const type of types) {
    if (!type || seen.has(type)) continue;
    seen.add(type);
    const value = type.kind === "ModelProperty" ? type.type : type;
    if (value.kind === "Model") {
      checkText(program, [...value.properties.values(), value.indexer?.value], seen);
    } else if (value.kind === "Union") {
      checkText(program, [...value.variants.values()].map((variant) => variant.type), seen);
    } else if (value.kind === "Scalar" && program.checker.getStdType("string") === baseOf(value)) {
      const limited = [type, value].some((t) => getMaxLength(program, t) !== undefined || getFormat(program, t) || isBounded(getPattern(program, t)));
      if (!limited) $lib.reportDiagnostic(program, { code: "missing-max-length", target: type });
    }
  }
}

// A pattern such as ^[A-Z]{2}$ also limits the length.
function isBounded(pattern) {
  return pattern !== undefined && /^\^[^|]*\$$/.test(pattern) && !/[*+]|,\}/.test(pattern);
}

function baseOf(scalar) {
  return scalar.baseScalar ? baseOf(scalar.baseScalar) : scalar;
}

setTypeSpecNamespace("App", $access, $needs);
