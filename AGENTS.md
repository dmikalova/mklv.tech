# mklv.tech

The home page, the legal pages and the warming service of mklv.tech. See
[README.md](README.md) for the routes and [docs/adr](docs/adr/) for the
decisions.

## Validation

Run `mage ci:fix && mage ci:check` before you call work done. It must print
`ALL GREEN`. After a change to a `.templ` file, run `mage templ` and commit the
generated file.

## Layout

| Path              | Role                                                       |
| ----------------- | ---------------------------------------------------------- |
| `cmd/mklv`        | The Cloud Run server                                       |
| `internal/server` | The routes, the sign-in and the cache rules                |
| `internal/warm`   | The discovery of the services and the calls to `/health`   |
| `internal/web`    | The pages, the legal text, the tools and the CSS           |

## Rules

- **`POST /api/warm` is a contract.** Cloud Scheduler posts to it every 10
  minutes. Do not change the path, the method, the statuses or the JSON fields
  without a change in the infrastructure repository. Do not put it behind a
  rate limit, a sign-in or an origin check.
- **The legal pages cover every mklv.tech site.** Keep `internal/web/legal.go`
  true. Change it in the same change as a new cookie, storage key or server
  data on any site. Change `Changed` with each change to either text. Common
  text is in the `legal` package of mklv-ui.
- **The privacy policy and the terms do not name keyforge.cards.** The policy
  only tells that the account also works on other sites.
- **Each tool needs a role.** Add a tool to `tools` in `internal/web/tools.go`
  with its site role. The home page then hides it from each other user. The
  tool must also check the role itself.
- **The home page is not in a shared cache.** It depends on the session. The
  legal pages do not read the session.
- **Only the tests set `Options.LoginKeys`.** Do not read it from a flag or the
  environment. A person with the key can sign in as each user.
- **Use theme roles for colors.** The CSS has no color value.
