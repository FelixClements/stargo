import type { Schemas } from "@/core/client";

export type Role = Schemas["Role"];

export const roleNames: Record<Role, string> = { member: "Member", manager: "Manager", owner: "Owner" };

/** The roles that somebody with this role may give. The server decides: this only leaves out what it refuses. */
export function rolesToGive(own: Role): Role[] {
  if (own === "member") {
    return [];
  }
  return own === "owner" ? ["member", "manager", "owner"] : ["member", "manager"];
}
