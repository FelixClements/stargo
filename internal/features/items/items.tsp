using Http;

namespace App;

model Item {
  @format("uuid") id: string;
  ...ItemFields;

  /** Quantity times price, minus the discount, in whole cents. */
  totalCents: int64;

  /** Missing when the author is no longer in the team. */
  authorName?: string;

  /** Whether the person who asks may change and delete it. */
  mayChange: boolean;

  /** Goes up with every change. Send it back when updating. */
  version: int32;

  createdAt: utcDateTime;
  updatedAt: utcDateTime;
}

model ItemFields {
  @minLength(1) @maxLength(200) name: string;
  @maxLength(5000) note: string;
  @minValue(1) @maxValue(100000) quantity: int32;
  @minValue(0) @maxValue(100000000) unitPriceCents: int64;
  @minValue(0) @maxValue(100) discountPercent: int32;
}

model ItemUpdate {
  ...ItemFields;

  /** The version this change is based on. */
  @minValue(1) version: int32;
}

model ItemTable {
  items: Item[];

  /** The number of items on all pages together. */
  count: int32;
}

/** Which items the table shows, and in which order. */
model ItemFilter {
  @query @maxLength(200) search?: string;
  @query sort?: "name" | "author" | "createdAt" = "createdAt";
}

model ItemFiles {
  /** The oldest first. */
  files: File[];
}

@route("/api/v1/teams/{teamId}/items")
interface Items {
  /** The items of the team, as a table. */
  @access(Access.member)
  @get
  list(...InTeam, ...TableQuery, ...ItemFilter): ItemTable | Problem;

  /** The same table, with all pages together, as an Excel file. */
  @access(Access.member)
  @route("/export")
  @get
  export(...InTeam, ...SortQuery, ...ItemFilter): FileDownload | Problem;

  @access(Access.member)
  @post
  create(...InTeam, @body body: ItemFields): {
    @statusCode _: 201;
    @body item: Item;
  } | Problem;

  @access(Access.member)
  @get
  get(...InTeam, @path @format("uuid") id: string): Item | Problem;

  /** Only the author or a manager. */
  @access(Access.member)
  @put
  update(...InTeam, @path @format("uuid") id: string, @body body: ItemUpdate): Item | Problem;

  /** Only the author or a manager. */
  @access(Access.member)
  @delete
  delete(...InTeam, @path @format("uuid") id: string): {
    @statusCode _: 204;
  } | Problem;

  /** Who changed what in this item and its files, newest first. */
  @access(Access.member)
  @route("/{id}/history")
  @get
  history(...InTeam, @path @format("uuid") id: string, ...CursorQuery): HistoryPage | Problem;

  @access(Access.member)
  @route("/{id}/files")
  @get
  files(...InTeam, @path @format("uuid") id: string): ItemFiles | Problem;

  /** Only the author of the item or a manager. */
  @access(Access.member)
  @route("/{id}/files")
  @post
  addFile(...InTeam, @path @format("uuid") id: string, ...FileUpload): {
    @statusCode _: 201;
    @body file: File;
  } | Problem;

  @access(Access.member)
  @route("/{id}/files/{fileId}")
  @get
  getFile(...InTeam, @path @format("uuid") id: string, @path @format("uuid") fileId: string): FileDownload | Problem;

  /** Only the author of the item or a manager. */
  @access(Access.member)
  @route("/{id}/files/{fileId}")
  @delete
  deleteFile(...InTeam, @path @format("uuid") id: string, @path @format("uuid") fileId: string): {
    @statusCode _: 204;
  } | Problem;
}
