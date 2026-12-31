using Http;

namespace App;

model TeamName {
  @minLength(1) @maxLength(100) name: string;
}

model NewTeam {
  @format("uuid") id: string;
}

model TeamMember {
  @format("uuid") userId: string;
  name: string;
  email: string;
  role: Role;

  /** Whether the person who asks may change the role and remove this person. */
  mayChange: boolean;
}

model TeamMembers {
  /** Sorted by name. */
  members: TeamMember[];
}

model RoleChange {
  role: Role;
}

model Invitation {
  @format("uuid") id: string;
  email: string;
  role: Role;
  invitedBy: string;
  expiresAt: utcDateTime;

  /** Whether the person who asks may withdraw it, or send it again. */
  mayChange: boolean;
}

model Invitations {
  /** Sorted by email address. */
  invitations: Invitation[];
}

model NewInvitation {
  @maxLength(254) email: string;
  role: Role;
}

@route("/api/v1/teams")
interface TeamsApi {
  /** Makes another team. Who does so is its owner. */
  @access(Access.user)
  @post
  create(@body body: TeamName): {
    @statusCode _: 201;
    @body team: NewTeam;
  } | Problem;

  @access(Access.owner)
  @route("{teamId}")
  @put
  rename(...InTeam, @body body: TeamName): {
    @statusCode _: 204;
  } | Problem;

  /** Deletes the team and all its data. */
  @access(Access.owner)
  @route("{teamId}")
  @delete
  delete(...InTeam): {
    @statusCode _: 204;
  } | Problem;
}

@route("/api/v1/teams/{teamId}/members")
interface MembersApi {
  @access(Access.member)
  @get
  list(...InTeam): TeamMembers | Problem;

  /** Nobody can give more than they have, or change somebody who has more. */
  @access(Access.manager)
  @put
  changeRole(...InTeam, @path @format("uuid") id: string, @body body: RoleChange): {
    @statusCode _: 204;
  } | Problem;

  /** Everybody can leave. Removing somebody else needs a manager. */
  @access(Access.member)
  @delete
  remove(...InTeam, @path @format("uuid") id: string): {
    @statusCode _: 204;
  } | Problem;
}

@route("/api/v1/teams/{teamId}/invitations")
interface InvitationsApi {
  @access(Access.manager)
  @get
  list(...InTeam): Invitations | Problem;

  /** Sends an email with a link. For an address that already has an invitation, only the new one works. */
  @access(Access.manager)
  @needs(Needs.mail)
  @post
  create(...InTeam, @body body: NewInvitation): {
    @statusCode _: 204;
  } | Problem;

  /** Withdraws an invitation. */
  @access(Access.manager)
  @delete
  delete(...InTeam, @path @format("uuid") id: string): {
    @statusCode _: 204;
  } | Problem;
}
