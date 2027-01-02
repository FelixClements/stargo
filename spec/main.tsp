import "@typespec/http";
import "@typespec/openapi";
import "@typespec/openapi3";
import "./lib/access.tsp";
import "./lib/common.tsp";
import "../internal/core/auth/account.tsp";
import "../internal/core/auth/administration.tsp";
import "../internal/core/auth/sign_in.tsp";
import "../internal/core/browsererrors/browser_errors.tsp";
import "../internal/core/files/files.tsp";
import "../internal/core/history/history.tsp";
import "../internal/core/members/teams.tsp";
import "../internal/core/users/me.tsp";
import "../internal/features/items/items.tsp";

using Http;

@service(#{ title: "myapp" })
namespace App;
