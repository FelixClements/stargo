using Http;

namespace App;

/** One change of one record. */
model HistoryEntry {
  @format("uuid") id: string;

  /** The kind of record: the name of its table. */
  table: string;

  @format("uuid") recordId: string;

  /** The name that the record had then, if it has one. */
  recordName?: string;

  action: "created" | "changed" | "deleted";
  changes: HistoryChange[];

  /** Who did it. Missing when that person is no longer in the team. */
  personName?: string;

  /** The app did it by itself, at a fixed time. */
  byApp: boolean;

  createdAt: utcDateTime;
}

model HistoryChange {
  /** The name of the column. */
  field: string;

  before?: unknown;
  after?: unknown;

  /** The history does not keep the values of this column. */
  hidden: boolean;
}

model HistoryPage {
  entries: HistoryEntry[];
  nextCursor?: string;
}

@route("/api/v1/teams/{teamId}/history")
interface HistoryApi {
  /** What happened in the team, newest first. */
  @access(Access.manager)
  @get
  list(...InTeam, ...CursorQuery): HistoryPage | Problem;
}
