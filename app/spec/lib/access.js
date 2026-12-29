import { createTypeSpecLibrary, setTypeSpecNamespace } from "@typespec/compiler";
import { getAllHttpServices } from "@typespec/http";
import { setExtension } from "@typespec/openapi";

export const $lib = createTypeSpecLibrary({
  name: "app",
  diagnostics: {
    "missing-access": {
      severity: "error",
      messages: {
        default:
          "This operation does not say who may call it. Add @access(Access.public), @access(Access.user) or @access(Access.admin).",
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

export function $onValidate(program) {
  const [services] = getAllHttpServices(program);
  for (const service of services) {
    for (const { operation } of service.operations) {
      if (!program.stateMap(accessKey).has(operation)) {
        $lib.reportDiagnostic(program, { code: "missing-access", target: operation });
      }
    }
  }
}

setTypeSpecNamespace("App", $access);
