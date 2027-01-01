using Http;

namespace App;

/** What people see of a file. Each feature has its own operations for the files of its records. */
model File {
  @format("uuid") id: string;
  name: string;

  /** What is in it. The page shows only the types that start with image/. */
  type: string;

  /** In bytes. */
  size: int64;

  createdAt: utcDateTime;
}

/** For an operation that adds a file. The request is the content itself, so a large file needs no memory. */
model FileUpload {
  @query @minLength(1) @maxLength(200) name: string;
  @header contentType: "application/octet-stream";
  @body content: bytes;
}

/** For an operation that gives a file. */
model FileDownload {
  @header contentType: "application/octet-stream";
  @body content: bytes;
}
