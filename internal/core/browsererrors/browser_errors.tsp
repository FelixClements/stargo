using Http;

namespace App;

/**
 * A mistake in a page, for the log of the app. It is text of the app itself, never what somebody
 * typed or what was on the screen. The patterns also leave no room for an email address or an ID.
 */
model BrowserError {
  /** The kind, such as TypeError. */
  @pattern("^[A-Za-z]{1,50}$") name: string;

  /** What went wrong, when the browser wrote that itself. */
  @maxLength(200) @pattern("^[\\w $.,#()'\"]*$") message: string;

  /** Where in the code: one place in a file for each line. */
  @maxLength(2000) @pattern("^([\\w$.]* ?/[\\w$./-]+:\\d+:\\d+\\n?)*$") stack: string;

  /** Which page, without the IDs in its address. */
  @maxLength(200) @pattern("^[A-Za-z_$./-]*$") page: string;
}

@route("/api/v1/browser-errors")
interface BrowserErrors {
  /** Everybody can send this, because pages without signing in also break. It is limited in size and number. */
  @access(Access.public)
  @post
  report(...BrowserError): void | Problem;
}
