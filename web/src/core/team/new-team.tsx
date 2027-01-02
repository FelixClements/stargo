import { api, unwrap } from "@/core/client";
import { Field, Form } from "@/core/form";

export function NewTeam() {
  return (
    <Form
      button="Make team"
      look="outline"
      send={async (read) => {
        const { id } = await unwrap(api.POST("/api/v1/teams", { body: { name: read("name") } }));
        window.location.assign(`/t/${id}`);
      }}
    >
      <Field label="Name of the new team" name="name" autoComplete="off" maxLength={100} required />
    </Form>
  );
}
