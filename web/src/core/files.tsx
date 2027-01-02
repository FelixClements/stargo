import { type ChangeEvent, useId } from "react";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import type { Schemas } from "@/core/client";
import { ConfirmButton } from "@/core/dialog";
import { Empty, ErrorMessage } from "@/core/error-message";
import { formatNumber } from "@/core/format";
import { useChange } from "@/core/queries";

const maxBytes = 25 * 1024 * 1024; // MaxBytes in internal/core/files

/** What `api.POST` needs to send a file. */
export const upload = (file: File) => ({
  body: "", // the types want a text here, and bodySerializer gives the file
  bodySerializer: () => file,
  headers: { "Content-Type": "application/octet-stream" },
});

/** The files of a record. `address` is that of the operation with the files: `/api/v1/teams/…/items/…/files`. */
export function Files(props: {
  files: Schemas["File"][];
  address: string;
  mayChange: boolean;
  add: (file: File) => Promise<unknown>;
  remove: (id: string) => Promise<unknown>;
}) {
  const id = useId();
  const add = useChange(async (file: File) => {
    if (file.size > maxBytes) {
      throw new Error("This file is too large. A file can be 25 MB.");
    }
    await props.add(file);
  }, "File added.");
  const remove = useChange(props.remove, "File deleted.");

  function choose(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    event.target.value = ""; // so that the same file can be chosen again
    if (file) {
      add.mutate(file);
    }
  }

  return (
    <div className="space-y-4">
      {props.files.length === 0 && <Empty>There are no files yet.</Empty>}
      <ul aria-label="Files" className="divide-y">
        {props.files.map((file) => (
          <li key={file.id} className="flex items-center gap-3 py-3">
            {file.type.startsWith("image/") && (
              <img src={`${props.address}/${file.id}`} alt="" loading="lazy" className="size-12 rounded-md border object-cover" />
            )}
            <a href={`${props.address}/${file.id}`} className="min-w-0 flex-1 wrap-anywhere underline underline-offset-4">
              {file.name}
            </a>
            <span className="text-muted-foreground text-sm">{sizeOf(file.size)}</span>
            {props.mayChange && (
              <ConfirmButton
                size="sm"
                aria-label={`Delete ${file.name}`}
                question={`Delete “${file.name}”?`}
                disabled={remove.isPending}
                act={() => remove.mutate(file.id)}
              >
                Delete
              </ConfirmButton>
            )}
          </li>
        ))}
      </ul>
      <ErrorMessage error={add.error ?? remove.error} />
      {props.mayChange && (
        <div className="space-y-2">
          <Label htmlFor={id}>{add.isPending ? "Sending the file…" : "Add a file"}</Label>
          <Input id={id} type="file" disabled={add.isPending} onChange={choose} />
          <p className="text-muted-foreground text-sm">A PDF, an image, a text or an Office document of at most 25 MB.</p>
        </div>
      )}
    </div>
  );
}

/** Such as 340 KB or 2.5 MB. */
export function sizeOf(bytes: number) {
  const kilobytes = Math.max(1, Math.round(bytes / 1024));
  return kilobytes < 1000 ? `${kilobytes} KB` : `${formatNumber(Math.round(bytes / 1024 / 102.4) / 10)} MB`;
}

/** Saves the answer of `api.GET(…, { parseAs: "blob" })` as a file on the computer of this person. @public */
export function save(content: unknown, name: string) {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(content as Blob);
  link.download = name;
  link.click();
  URL.revokeObjectURL(link.href);
}
