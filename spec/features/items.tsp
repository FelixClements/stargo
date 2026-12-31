import "@typespec/http";
import "../lib/access.tsp";
import "../lib/common.tsp";

using Http;

namespace App;

model Item {
  @format("uuid") id: string;
  name: string;
  note: string;

  /** Goes up with every change. Send it back when updating. */
  version: int32;

  createdAt: utcDateTime;
  updatedAt: utcDateTime;
}

model ItemFields {
  @minLength(1) @maxLength(200) name: string;
  @maxLength(5000) note: string;
}

model ItemUpdate {
  ...ItemFields;

  /** The version this change is based on. */
  @minValue(1) version: int32;
}

model ItemList {
  items: Item[];

  /** Missing on the last page. */
  nextCursor?: string;
}

model AdminItem {
  ...Item;
  ownerEmail: string;
}

model AdminItemTable {
  items: AdminItem[];
  total: int32;
}

@route("/api/v1/items")
interface Items {
  /** The user's own items, newest first. */
  @access(Access.user)
  @get
  list(...CursorQuery): ItemList | Problem;

  @access(Access.user)
  @post
  create(@body body: ItemFields): {
    @statusCode _: 201;
    @body item: Item;
  } | Problem;

  @access(Access.user)
  @get
  get(@path @format("uuid") id: string): Item | Problem;

  @access(Access.user)
  @put
  update(@path @format("uuid") id: string, @body body: ItemUpdate): Item | Problem;

  @access(Access.user)
  @delete
  delete(@path @format("uuid") id: string): {
    @statusCode _: 204;
  } | Problem;
}

@route("/api/v1/admin/items")
interface AdminItems {
  /** Items of all users, as a sortable table. */
  @access(Access.admin)
  @get
  list(...TableQuery, @query sort?: "name" | "owner" | "createdAt" = "createdAt"): AdminItemTable | Problem;
}
