using Http;

namespace App;

model Account {
  name: string;
  email: string;

  /** Without a password, the sign-in service decides about the name and the address. */
  hasPassword: boolean;

  /** Whether an account of single sign-on belongs to this one. */
  hasSso: boolean;

  /** Whether this session may now do what needs a recent sign-in. */
  isProven: boolean;

  /** An account of single sign-on that waits for a yes to connect it. */
  waiting?: string;

  teams: AccountTeam[];

  /** The one that was used last comes first. */
  sessions: Session[];
}

model AccountTeam {
  ...MyTeam;
  afterDeletion: AfterDeletion;
}

/** What happens to a team when the account of this person is deleted. */
enum AfterDeletion {
  /** It goes on without this person. */
  stays,

  /** Nobody else is in it, so it is deleted too. */
  goes,

  /** Somebody else must be owner first. */
  needsOwner,
}

model Session {
  @format("uuid") id: string;

  /** Such as "Firefox on Windows", or empty when it is unknown. */
  device: string;

  createdAt: utcDateTime;
  seenAt: utcDateTime;
  isCurrent: boolean;
}

model PersonName {
  @minLength(1) @maxLength(100) name: string;
}

model Proof {
  @maxLength(128) password: string;
}

model PasswordChange {
  password: NewPassword;
}

/** Where to send the browser. The cookie lets only this browser come back. */
model GoToSignIn {
  @header("Set-Cookie") setCookie: string;
  url: string;
}

model NewAddress {
  email: string;

  /** An account without a password gets one, together with this address. */
  needsPassword: boolean;
}

model AddressConfirmation {
  ...LinkToken;
  password?: NewPassword;
}

model AccountDeletion {
  /** The teams that the page said would go too. */
  @maxItems(1000) teams: Uuid[];
}

@format("uuid")
scalar Uuid extends string;

model Done {
  @statusCode _: 204;
}

/** What people do with their own account. Most changes need a recent sign-in: code prove_first. */
@route("/api/v1/account")
interface AccountApi {
  @access(Access.user)
  @get
  get(): Account | Problem;

  @access(Access.user)
  @needs(Needs.email)
  @route("name")
  @put
  rename(@body body: PersonName): Done | Problem;

  /** Shows again who is there, with the password. */
  @access(Access.user)
  @needs(Needs.email)
  @route("proof/password")
  @post
  proveWithPassword(@body body: Proof): Done | Problem;

  /** Shows again who is there, at the sign-in service. */
  @access(Access.user)
  @needs(Needs.sso)
  @route("proof/sso")
  @post
  proveWithSso(): GoToSignIn | Problem;

  /** Ends all other sessions. */
  @access(Access.user)
  @needs(Needs.email)
  @route("password")
  @put
  changePassword(@body body: PasswordChange): Done | Problem;

  /** From then on, only single sign-on works. */
  @access(Access.user)
  @needs(Needs.both)
  @route("password")
  @delete
  removePassword(): Done | Problem;

  /** Sends a link to the new address. The answer does not tell whether somebody has it already. */
  @access(Access.user)
  @needs(Needs.email)
  @route("address")
  @post
  changeAddress(@body body: EmailAddress): EmailComes | Problem;

  /** Tells what the link is for, only to the person who asked for it. */
  @access(Access.user)
  @needs(Needs.email)
  @route("address/link")
  @post
  openAddress(@body body: LinkToken): NewAddress | Problem;

  @access(Access.user)
  @needs(Needs.email)
  @route("address")
  @put
  confirmAddress(@body body: AddressConfirmation): Done | Problem;

  /** Starts connecting an account of single sign-on. */
  @access(Access.user)
  @needs(Needs.both)
  @route("sso")
  @post
  connect(): GoToSignIn | Problem;

  /** Says yes to the account that waits. */
  @access(Access.user)
  @needs(Needs.both)
  @route("sso")
  @put
  confirmConnection(): Done | Problem;

  /** From then on, only the password works. */
  @access(Access.user)
  @needs(Needs.both)
  @route("sso")
  @delete
  disconnect(): Done | Problem;

  /** Signs out everywhere else. */
  @access(Access.user)
  @route("sessions")
  @delete
  endOtherSessions(): Done | Problem;

  @access(Access.user)
  @route("sessions/{id}")
  @delete
  endSession(@path @format("uuid") id: string): Done | Problem;

  @access(Access.user)
  @route("deletion")
  @post
  delete(@body body: AccountDeletion): SignedOut | Problem;
}

/** The answer ends the session. */
model SignedOut {
  @statusCode _: 204;
  @header("Set-Cookie") setCookie: string;
}
