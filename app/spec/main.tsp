import "@typespec/http";
import "@typespec/openapi";
import "@typespec/openapi3";
import "./lib/access.tsp";
import "./lib/common.tsp";
import "./features/me.tsp";
import "./features/items.tsp";

using Http;

@service(#{ title: "myapp" })
namespace App;
