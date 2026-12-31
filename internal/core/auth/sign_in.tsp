using Http;

namespace App;

/** Which ways to sign in this app has. */
model SignInOptions {
  sso: boolean;
  email: boolean;

  /** Everybody may make an account with an email address. */
  signUp: boolean;

  /** The app can send email, so invitations work. */
  mail: boolean;
}

model PasswordSignIn {
  @maxLength(254) email: string;
  @maxLength(128) password: string;
}

model EmailAddress {
  @maxLength(254) email: string;
}

model LinkToken {
  @maxLength(100) token: string;
}

model EmailLink {
  email: string;

  /** A new account needs a name and a password, and a reset only a password. */
  newAccount: boolean;
}

/** Long passwords are strong. Rules about capitals and signs only make them hard to remember. */
@minLength(12)
@maxLength(128)
scalar NewPassword extends string;

model PasswordChoice {
  ...LinkToken;
  password: NewPassword;
}

model NewAccount {
  ...PasswordChoice;
  @minLength(1) @maxLength(100) name: string;
}

model OpenInvitation {
  team: string;
  invitedBy: string;
  role: Role;
  email: string;

  /** Whether this address already has an account with a password. */
  hasAccount: boolean;

  /** The address of the person who is signed in, if there is one. */
  signedInAs?: string;
}

model JoinedTeam {
  @format("uuid") teamId: string;
}

/** The answer starts a session. */
model SignedIn {
  @statusCode _: 204;
  @header("Set-Cookie") setCookie: string;
}

/** The same answer for every address, so nobody can find out who has an account. */
model EmailComes {
  @statusCode _: 204;
}

@route("/api/v1/sign-in")
interface SignInApi {
  @access(Access.public)
  @get
  options(): SignInOptions | Problem;

  @access(Access.public)
  @needs(Needs.email)
  @route("password")
  @post
  withPassword(@body body: PasswordSignIn): SignedIn | Problem;

  /** Sends a link to make an account. */
  @access(Access.public)
  @needs(Needs.signUp)
  @route("new-account")
  @post
  signUp(@body body: EmailAddress): EmailComes | Problem;

  /** Sends a link to choose another password. */
  @access(Access.public)
  @needs(Needs.email)
  @route("forgotten-password")
  @post
  forgotPassword(@body body: EmailAddress): EmailComes | Problem;

  /** Tells what a link is for. It does not use the link up, because mail scanners open links too. */
  @access(Access.public)
  @needs(Needs.email)
  @route("link")
  @post
  openLink(@body body: LinkToken): EmailLink | Problem;

  @access(Access.public)
  @needs(Needs.email)
  @route("link/new-account")
  @post
  createAccount(@body body: NewAccount): SignedIn | Problem;

  /** Ends all other sessions of the account. */
  @access(Access.public)
  @needs(Needs.email)
  @route("link/new-password")
  @post
  choosePassword(@body body: PasswordChoice): SignedIn | Problem;
}

@route("/api/v1/invitation")
interface InvitationApi {
  /** Tells what an invitation is for, without using it up. */
  @access(Access.public)
  @post
  open(@body body: LinkToken): OpenInvitation | Problem;

  /** Only somebody with the invited address, which was checked, can accept. */
  @access(Access.user)
  @route("accept")
  @post
  accept(@body body: LinkToken): JoinedTeam | Problem;

  /** Makes an account for the invited address, and accepts. */
  @access(Access.public)
  @needs(Needs.email)
  @route("new-account")
  @post
  createAccount(@body body: NewAccount): SignedIn | Problem;
}
