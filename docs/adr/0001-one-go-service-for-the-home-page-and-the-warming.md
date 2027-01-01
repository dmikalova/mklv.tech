# 0001: One Go service for the home page and the warming

Status: accepted (2027-01-01).

## Context

mklv.tech was a Deno app with one static page and the route `/api/warm`. The
other sites are Go services with templ and mklv-ui. They share the themes, the
account menu, the headers, the rate limits and the checks. The Deno app had none
of these.

The tools on mklv.tech now have accounts (login ADR 0008). The home page must
show a user their tools. The sites also need their own privacy policy and terms.

## Decision

**mklv.tech is a Go service with templ and mklv-ui. It serves the home page, the
legal pages of all the mklv.tech sites, and the warming of the Cloud Run
services.**

- **The deploy does not change.** The service name, the port, the variables and
  the service account are the same. CI builds the image from the `Dockerfile`.
- **The warming does not change.** The path, the method, the statuses, the JSON
  fields, the label and the 5 seconds for each service are the same. The
  requests to the Cloud Run Admin API use `net/http`, not the Google client
  library, because two requests do not need it.
- **The home page is public.** It shows a tool only to a user with the site role
  of the tool. This only hides a link. Each tool checks the role itself.
- **The roles decide, not the admin flag.** The login service puts all the
  mklv.tech roles in the token of an admin.
- **The legal pages are here.** They use the `legal` package of mklv-ui with the
  facts of mklv.tech. They do not name other families of sites. They tell that
  the account also works on other sites.
- **The pages load no Datastar.** No page changes without a page load. Set
  `Datastar` in `web.Site` when a page needs it.

## Alternatives

| Alternative                            | Why not                                                       |
| -------------------------------------- | ------------------------------------------------------------- |
| Keep Deno and add the pages there      | It needs a copy of the frame, the themes and the token check  |
| A separate service for the warming     | It needs a change in the infrastructure, and one more service |
| One policy on keyforge.cards for all   | The two families of sites have different cookies and data     |

## Consequences

- An error in the pages can stop the warming, because they are one binary.
- The request limit of mklv-ui now applies to the pages, but not to `/health`
  and `/api/warm`.
- `/index.html` is gone. An unknown path shows the home page with the status
  404.
- The log is JSON.
