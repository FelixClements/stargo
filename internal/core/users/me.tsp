using Http;

namespace App;

model Me {
  @format("uuid") id: string;
  email: string;
  name: string;
  isAdmin: boolean;

  /** Whether this user may make another team. */
  mayMakeTeam: boolean;

  /** Everybody who is new joins the same team. */
  sharedTeam: boolean;

  /** Of the app, such as Europe/Amsterdam. The pages show times in it. */
  timeZone: string;

  /** Sorted by name. */
  teams: MyTeam[];
}

model MyTeam {
  @format("uuid") id: string;
  name: string;
  role: Role;
}

/** What somebody may do in a team. */
enum Role {
  owner,
  manager,
  member,
}

@route("/api/v1/me")
interface MeApi {
  /** The signed-in user and their teams. */
  @access(Access.user)
  @get
  get(): Me | Problem;
}
