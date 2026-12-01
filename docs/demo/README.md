# Demo scenarios

Short, runnable tours of the mock server. Each scenario starts a fresh server, runs a few `curl` commands against it and stops it. You can play them in your terminal, step by step, or record them as GIFs.

| Scenario | Shows |
|---|---|
| [`01-quick-start`](scenarios/01-quick-start.sh) | Register the simplest mock and call it, then add the optional parts: a path parameter, a query criterion, templates and a delay, and fix a missing header with a template default. |
| [`02-admin-security`](scenarios/02-admin-security.sh) | API keys on every Admin endpoint, duplicates, ownership, locks and the admin role. |
| [`03-matching`](scenarios/03-matching.sh) | Precedence of static segments and match criteria, namespaces, random delays and ambiguous mocks. |
| [`04-persistence-and-ttl`](scenarios/04-persistence-and-ttl.sh) | Mocks surviving a restart, and a mock expiring with `ttl_seconds`. |
| [`05-delete-and-restore`](scenarios/05-delete-and-restore.sh) | Delete and restore a mock, and bulk delete a namespace. |

## Watch them

### Quick start

![Quick start](gifs/01-quick-start.gif)

### Admin API security

![Admin API security](gifs/02-admin-security.gif)

### Matching

![Matching](gifs/03-matching.gif)

### Persistence and TTL

![Persistence and TTL](gifs/04-persistence-and-ttl.gif)

### Delete and restore

![Delete and restore](gifs/05-delete-and-restore.gif)

## Play them

Requirements: Go, `bash`, `curl` and `jq`. The scenarios use the default listeners, `127.0.0.1:8081` and `127.0.0.1:8080`, so stop any other server on them first.

```sh
docs/demo/demo.sh play            # every scenario
docs/demo/demo.sh play 03         # one scenario, by number or name
docs/demo/demo.sh play -s 02      # wait for Enter before each step
docs/demo/demo.sh list
```

## Try things yourself

Start the demo server and load the same shell variables the scenarios use:

```sh
cd docs/demo
./server.sh start --fresh         # builds the binary, wipes .data, waits until ready
source env.sh                     # $ADMIN, $DATA, $ALICE, $BOB, $CAROL, $JSON

curl -s $ADMIN/mocks -H "$BOB" -H "$JSON" -d @mocks/user.json | jq
curl -si "$DATA/users/42?verbose=true" -H 'X-Request-Id: abc'

./server.sh logs                  # the server's JSON log
./server.sh stop
```

The identities come from [`keys.json`](keys.json): `alice` is an `admin`, `bob` and `carol` are editors. These keys are public demo values: never use them outside a demo. The mock definitions are in [`mocks/`](mocks/), and the server keeps its data in `docs/demo/.data`.

`env.sh` also sets `CURL_HOME` to this directory, so that `curl` reads [`.curlrc`](.curlrc) and ends every response with a newline, and it makes `time` print only the elapsed time.

## Record the GIFs

Recording needs [VHS](https://github.com/charmbracelet/vhs), which needs `ttyd` and `ffmpeg`:

```sh
docs/demo/demo.sh record          # every scenario, into docs/demo/gifs/
docs/demo/demo.sh record 01       # one scenario
docs/demo/demo.sh tape 01         # print the generated tape
```

The tapes are generated from the scenario files, so the GIFs always show what `play` runs. Do not edit a tape: edit the scenario and record it again.

## Write a scenario

A scenario is a file `scenarios/NN-name.sh` with one step per line:

| Line | Meaning |
|---|---|
| `#: title: <text>` | The scenario's title, used by `list` and `play`. |
| `# <text>` | Narration, shown as a shell comment. |
| `#! clear` | Clear the screen. |
| `#! pause <seconds>` | In recordings only, hold the frame longer. |
| anything else | A command, shown and then run in `docs/demo` with `env.sh` sourced. |

A command must fit on one line. Shell variables persist from one step to the next, as in `ID=$(...)` followed by `$ID`.
