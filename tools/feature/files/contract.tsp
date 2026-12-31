using Http;

namespace App;

model [[.Type]] {
  @format("uuid") id: string;
  name: string;

  /** Whether the person who asks may change and delete it. */
  mayChange: boolean;

  /** Goes up with every change. Send it back when updating. */
  version: int32;

  createdAt: utcDateTime;
  updatedAt: utcDateTime;
}

model [[.Type]]Fields {
  @minLength(1) @maxLength(200) name: string;
}

model [[.Type]]Update {
  ...[[.Type]]Fields;

  /** The version this change is based on. */
  @minValue(1) version: int32;
}

model [[.Type]]List {
  items: [[.Type]][];

  /** Missing on the last page. */
  nextCursor?: string;
}

@route("/api/v1/teams/{teamId}/[[.Path]]")
interface [[.Types]] {
  /** The [[.LabelOne]] records of the team, newest first. */
  @access(Access.member)
  @get
  list(...InTeam, ...CursorQuery): [[.Type]]List | Problem;

  @access(Access.member)
  @post
  create(...InTeam, @body body: [[.Type]]Fields): {
    @statusCode _: 201;
    @body created: [[.Type]];
  } | Problem;

  @access(Access.member)
  @get
  get(...InTeam, @path @format("uuid") id: string): [[.Type]] | Problem;

  /** Only the author or a manager. */
  @access(Access.member)
  @put
  update(...InTeam, @path @format("uuid") id: string, @body body: [[.Type]]Update): [[.Type]] | Problem;

  /** Only the author or a manager. */
  @access(Access.member)
  @delete
  delete(...InTeam, @path @format("uuid") id: string): {
    @statusCode _: 204;
  } | Problem;
}
