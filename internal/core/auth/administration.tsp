using Http;

namespace App;

model UserSummary {
  @format("uuid") id: string;
  name: string;
  email: string;
  isAdmin: boolean;
  isBlocked: boolean;
  createdAt: utcDateTime;
}

model UserTable {
  users: UserSummary[];

  /** The number of users on all pages together. */
  count: int32;
}

model UserDetails {
  ...UserSummary;

  /** False when the sign-in service does not say that it checked the address. It can be of somebody else. */
  isAddressChecked: boolean;

  /** Otherwise with single sign-on. */
  hasPassword: boolean;

  /** An administrator or a command on the server gave these rights. */
  isAdminByApp: boolean;

  /** The sign-in service says so. When it still does at the next sign-in, these rights come back. */
  isAdminBySso: boolean;

  /** The number of places where this user is signed in. */
  sessions: int32;

  teams: AccountTeam[];
}

model TeamSummary {
  @format("uuid") id: string;
  name: string;
  people: int32;
  createdAt: utcDateTime;
}

model TeamTable {
  teams: TeamSummary[];

  /** The number of teams on all pages together. */
  count: int32;
}

model SearchQuery {
  @query @maxLength(200) search?: string;
  @query @minValue(1) @maxValue(10000) page?: int32 = 1;
  @query @minValue(1) @maxValue(100) pageSize?: int32 = 25;
}

/** Each change needs a recent sign-in, and is in the log with both users. */
@route("/api/v1/admin/users")
interface UsersApi {
  /** Finds a name, an address or an ID. */
  @access(Access.admin)
  @get
  list(...SearchQuery): UserTable | Problem;

  @access(Access.admin)
  @get
  get(@path @format("uuid") id: string): UserDetails | Problem;

  /** Ends all sessions, links and invitations of this user, and stops new ones. */
  @access(Access.admin)
  @route("{id}/block")
  @put
  block(@path @format("uuid") id: string): Done | Problem;

  @access(Access.admin)
  @route("{id}/block")
  @delete
  unblock(@path @format("uuid") id: string): Done | Problem;

  @access(Access.admin)
  @route("{id}/administrator")
  @put
  makeAdministrator(@path @format("uuid") id: string): Done | Problem;

  @access(Access.admin)
  @route("{id}/administrator")
  @delete
  removeAdministrator(@path @format("uuid") id: string): Done | Problem;

  @access(Access.admin)
  @route("{id}/sessions")
  @delete
  endSessions(@path @format("uuid") id: string): Done | Problem;
}

/** The teams next to the one that everybody joins, such as those from before that setting. */
@route("/api/v1/admin/teams")
interface OtherTeamsApi {
  @access(Access.admin)
  @needs(Needs.sharedTeam)
  @get
  list(...SearchQuery): TeamTable | Problem;

  /** Deletes the team and all its data, without showing that data. */
  @access(Access.admin)
  @needs(Needs.sharedTeam)
  @delete
  delete(@path @format("uuid") id: string): Done | Problem;
}
