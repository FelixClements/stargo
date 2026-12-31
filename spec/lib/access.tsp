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

/** What an app can have switched off. See SIGN_IN, SIGN_UP, NEW_USERS and SMTP_HOST in .env.example. */
enum Needs {
  /** Signing in with an email address and a password. */
  email,

  /** Single sign-on. */
  sso,

  /** Both of these, so somebody can connect them. */
  both,

  /** One team that everybody joins. */
  sharedTeam,

  /** Everybody may make an account with an email address. */
  signUp,

  /** The app can send email. */
  mail,
}

/** The operation does not exist when the app does not have this. */
extern dec needs(target: TypeSpec.Reflection.Operation, what: Needs);
