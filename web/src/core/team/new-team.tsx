import { useMutation } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { api, unwrap } from "@/core/client";
import { ErrorMessage } from "@/core/error-message";
import { Field, onSubmit } from "@/core/field";

export function NewTeam() {
  const create = useMutation({
    mutationFn: (name: string) => unwrap(api.POST("/api/v1/teams", { body: { name } })),
    onSuccess: ({ id }) => window.location.assign(`/t/${id}`),
  });
  return (
    <form onSubmit={onSubmit((read) => create.mutate(read("name")))} className="space-y-4">
      <Field label="Name of the new team" name="name" autoComplete="off" maxLength={100} required />
      <ErrorMessage error={create.error} />
      <Button type="submit" variant="outline" disabled={create.isPending}>
        Make team
      </Button>
    </form>
  );
}
