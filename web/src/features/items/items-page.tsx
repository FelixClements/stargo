import { useInfiniteQuery } from "@tanstack/react-query";
import { useState } from "react";
import { ErrorMessage } from "@/components/error-message";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { ItemForm } from "./item-form";
import { type Item, itemsQuery, useDeleteItem } from "./queries";

export function ItemsPage() {
  const items = useInfiniteQuery(itemsQuery);
  const all = items.data?.pages.flatMap((page) => page.items) ?? [];

  return (
    <>
      <h1 className="text-2xl font-semibold">Items</h1>
      <Card>
        <CardHeader>
          <CardTitle>New item</CardTitle>
        </CardHeader>
        <CardContent>
          <ItemForm />
        </CardContent>
      </Card>
      <ErrorMessage error={items.error} />
      {items.isPending && <p>Loading…</p>}
      {items.isSuccess && all.length === 0 && <p className="text-muted-foreground">You have no items yet.</p>}
      <ul className="space-y-3">
        {all.map((item) => (
          <ItemRow key={item.id} item={item} />
        ))}
      </ul>
      {items.hasNextPage && (
        <Button variant="outline" onClick={() => items.fetchNextPage()} disabled={items.isFetchingNextPage}>
          Show more
        </Button>
      )}
    </>
  );
}

function ItemRow({ item }: { item: Item }) {
  const [editing, setEditing] = useState(false);
  const remove = useDeleteItem();

  if (editing) {
    return (
      <li className="rounded-lg border p-4">
        {/* The key loads the newest values into the form after a version conflict. */}
        <ItemForm key={item.version} item={item} onDone={() => setEditing(false)} />
      </li>
    );
  }
  return (
    <li className="flex items-start gap-3 rounded-lg border p-4">
      <div className="min-w-0 flex-1">
        <p className="font-medium wrap-anywhere">{item.name}</p>
        <p className="text-muted-foreground text-sm wrap-anywhere whitespace-pre-wrap">{item.note}</p>
        <ErrorMessage error={remove.error} />
      </div>
      <Button variant="outline" size="sm" aria-label={`Edit ${item.name}`} onClick={() => setEditing(true)}>
        Edit
      </Button>
      <Button
        variant="outline"
        size="sm"
        aria-label={`Delete ${item.name}`}
        disabled={remove.isPending}
        onClick={() => window.confirm(`Delete "${item.name}"?`) && remove.mutate(item.id)}
      >
        Delete
      </Button>
    </li>
  );
}
