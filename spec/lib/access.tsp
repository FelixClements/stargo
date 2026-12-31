import "@typespec/openapi";
import "./access.js";

namespace App;

/** Who may call an operation. */
enum Access {
  /** Everyone, also without signing in. */
  public,

  /** Every signed-in user, for their own account and teams. */
  user,

  /** Everybody in the team in the address. Also manager and owner need {teamId} in the address: `...InTeam`. */
  member,

  /** Managers and owners of the team. */
  manager,

  /** Owners of the team. */
  owner,

  /** Administrators of the app. They cannot see the data of teams. */
  admin,
}

/** Required on every operation. The build fails without it. */
extern dec access(target: TypeSpec.Reflection.Operation, level: Access);
