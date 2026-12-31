import "@typespec/openapi";
import "./access.js";

namespace App;

/** Who may call an operation. */
enum Access {
  /** Everyone, also without signing in. */
  public,

  /** Every signed-in user. The queries of the feature check the owner. */
  user,

  /** Administrators only. */
  admin,
}

/** Required on every operation. The build fails without it. */
extern dec access(target: TypeSpec.Reflection.Operation, level: Access);
