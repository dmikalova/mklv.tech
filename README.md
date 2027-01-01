# mklv.tech

The home page of [mklv.tech](https://mklv.tech), and the service that keeps the
other Cloud Run services warm. It is a Go service with templ pages. The
decisions are in [docs/adr](docs/adr/).

## Pages

| Route      | Content                                                          |
| ---------- | ---------------------------------------------------------------- |
| `/`        | The links to the projects, a sign-in, and the tools of the user  |
| `/privacy` | The privacy policy of all the mklv.tech sites                    |
| `/terms`   | The terms of use of all the mklv.tech sites                      |

The accounts are those of the
[login service](https://github.com/dmikalova/login). The home page shows a tool
only to a user with the site role of the tool. An admin has each role. A role
change has an effect after 15 minutes at most. The service checks the session
with the public keys of the login service, so it needs no secret.

## Warming

`POST /api/warm` finds the Cloud Run services with the label `warm=true` and
calls `/health` of each one. Cloud Scheduler posts to it every 10 minutes.

- The answer is 200 with a summary in JSON, also if a service fails.
- The answer is 500 if the service cannot list the Cloud Run services.
- Each service has 5 seconds to answer.
- The service account of the service needs `roles/run.viewer`.

A service gets the label from `warm = true` in the `cloud-run-app` module of the
infrastructure repository. That is the default.

## Settings

| Variable              | Default               | Use                          |
| --------------------- | --------------------- | ---------------------------- |
| `PORT`                | `8080`                | The port of the server       |
| `GCP_PROJECT_ID`      | `mklv-infrastructure` | The project of the services  |
| `GCP_REGION`          | `us-west1`            | The region of the services   |
| `RATE_LIMIT_DISABLED` |                       | `true` turns the limits off  |

## Development

```bash
# Start the server on port 8080.
go run ./cmd/mklv

# Generate the Go code after a change to a .templ file.
mage templ

# Check all before a commit.
mage ci:fix && mage ci:check
```
