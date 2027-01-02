import "@typespec/http";

using Http;

namespace App;

/** The one error format of the API (RFC 9457). Handlers return a Go error; internal/core/contract turns it into this. */
@error
model Problem {
  @header contentType: "application/problem+json";

  /** Short text for people. */
  title: string;

  status: int32;

  /** Stable code for programs, such as not_found. */
  code: string;

  /** Extra explanation, if there is any. */
  detail?: string;

  /** Find this ID in the server log. */
  requestId: string;

  /** With code version_conflict: the version the record has now. */
  currentVersion?: int32;
}

/** For operations of a team: @route("/api/v1/teams/{teamId}/...") */
model InTeam {
  @path @format("uuid") teamId: string;
}

/** Query parameters for a list with cursor paging, the default for lists. */
model CursorQuery {
  /** `nextCursor` from the previous page. Do not build or read this value. */
  @query @maxLength(200) cursor?: string;

  @query @minValue(1) @maxValue(100) limit?: int32 = 50;
}

/** Query parameters for a sortable table with page numbers. */
model TableQuery {
  ...SortQuery;
  @query @minValue(1) @maxValue(10000) page?: int32 = 1;
  @query @minValue(1) @maxValue(100) pageSize?: int32 = 25;
}

/** The part of TableQuery that also counts when somebody saves the whole table as an Excel file. */
model SortQuery {
  @query direction?: "asc" | "desc" = "asc";
}
