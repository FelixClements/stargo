import { useMutation } from "@tanstack/react-query";
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ErrorMessage } from "@/core/error-message";

/** The name of a page, also in the tab of the browser. Its buttons are next to it. */
export function Title({ name, children }: { name: string; children?: ReactNode }) {
  useEffect(() => {
    document.title = `${name} · myapp`;
  }, [name]);
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <h1 className="text-2xl font-semibold wrap-anywhere">{name}</h1>
      <div className="flex gap-2">{children}</div>
    </div>
  );
}

/** One subject on a page. */
export function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2>{title}</h2>
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-6">{children}</CardContent>
    </Card>
  );
}

/** For what nobody can undo: the button works only after typing a word. */
export function TypeToConfirm(props: { warning: string; word: string; button: string; act: () => Promise<unknown> }) {
  const id = useId();
  const [typed, setTyped] = useState("");
  const acting = useRef(false); // two fast clicks are faster than turning the button off
  const act = useMutation({
    mutationFn: props.act,
    onSettled: () => {
      acting.current = false;
    },
  });

  function start() {
    if (!acting.current) {
      acting.current = true;
      act.mutate();
    }
  }

  return (
    <div className="space-y-4">
      <div className="space-y-2">
        <Label htmlFor={id} className="leading-normal wrap-anywhere">
          {props.warning} Type {props.word} to confirm.
        </Label>
        <Input id={id} autoComplete="off" value={typed} onChange={(event) => setTyped(event.target.value)} />
      </div>
      <ErrorMessage error={act.error} />
      <Button variant="destructive" disabled={typed !== props.word || act.isPending} onClick={start}>
        {props.button}
      </Button>
    </div>
  );
}
