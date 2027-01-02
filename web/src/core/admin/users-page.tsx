import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { api, unwrap } from "@/core/client";
import { formatDate } from "@/core/format";
import { Title } from "@/core/section";
import { DataTable, type TableAddress } from "@/core/table";

export function UsersPage({ address }: { address: TableAddress }) {
  const users = useQuery({
    queryKey: ["users", address],
    queryFn: () => unwrap(api.GET("/api/v1/admin/users", { params: { query: address } })),
    placeholderData: keepPreviousData,
  });
  return (
    <>
      <Title name="Users" />
      <DataTable
        of={users}
        rows={users.data?.users}
        count={users.data?.count}
        address={address}
        searchBy="Search by name, email address or number"
        empty="There is nobody yet."
        columns={[
          {
            label: "Name",
            show: ({ id, name, email, isAdmin, isBlocked }) => (
              <>
                <Link to="/users/$userId" params={{ userId: id }} className="font-medium underline">
                  {name || email || id}
                </Link>
                {isAdmin && " (administrator)"}
                {isBlocked && " (blocked)"}
                <p className="text-muted-foreground">{email}</p>
              </>
            ),
          },
          { label: "Since", show: ({ createdAt }) => formatDate(createdAt) },
        ]}
      />
    </>
  );
}
