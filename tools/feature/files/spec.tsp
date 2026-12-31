import "@typespec/http";
import "../lib/access.tsp";
import "../lib/common.tsp";

using Http;

namespace App;

model [[.Type]] {
  @format("uuid") id: string;
  name: string;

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

@route("/api/v1/[[.Path]]")
interface [[.Types]] {
  /** The user's own [[.LabelOne]] records, newest first. */
  @access(Access.user)
  @get
  list(...CursorQuery): [[.Type]]List | Problem;

  @access(Access.user)
  @post
  create(@body body: [[.Type]]Fields): {
    @statusCode _: 201;
    @body created: [[.Type]];
  } | Problem;

  @access(Access.user)
  @get
  get(@path @format("uuid") id: string): [[.Type]] | Problem;

  @access(Access.user)
  @put
  update(@path @format("uuid") id: string, @body body: [[.Type]]Update): [[.Type]] | Problem;

  @access(Access.user)
  @delete
  delete(@path @format("uuid") id: string): {
    @statusCode _: 204;
  } | Problem;
}
