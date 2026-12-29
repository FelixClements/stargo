import "@typespec/http";
import "../lib/access.tsp";
import "../lib/common.tsp";

using Http;

namespace App;

model Me {
  id: string;
  email: string;
  name: string;
  isAdmin: boolean;
}

@route("/api/v1/me")
interface MeApi {
  /** The signed-in user. */
  @access(Access.user)
  @get
  get(): Me | Problem;
}
