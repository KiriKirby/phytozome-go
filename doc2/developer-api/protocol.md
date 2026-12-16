# Protocol and transports

## One-shot calls

```sh
./core.bin api call --request request.json --pretty workflow.run
```

`--request -` reads UTF-8 JSON from stdin. Stdout contains exactly one JSON
result. Diagnostics use stderr. A non-zero process exit means no successful API
result was returned.

## Persistent JSON-lines service

`./core.bin api serve` reads UTF-8 newline-delimited JSON from stdin. In the
Windows desktop archive, process APIs such as Python `subprocess` can execute
`core.bin` directly and capture its standard streams. Prefer the bundled Python
client instead of typing `.\core.bin` at a PowerShell prompt because `.bin` is
not a PowerShell executable extension. The `phytozome-go.exe` file is a
graphical launcher with no console streams.

```json
{"jsonrpc":"2.0","id":1,"method":"species.list","params":{"database":"phytozome","search":"soybean"}}
```

Responses use the same `id`. Long operations also emit notifications:

```json
{"jsonrpc":"2.0","method":"event","params":{"time":"2026-12-16T12:00:00Z","level":"info","stage":"blast","job":"enzyme_panel","target":"soybean","current":12,"total":20,"message":"Finished target export."}}
```

Clients distinguish notifications by the absence of `id`. Send one complete
request per line; embedded newlines stay escaped inside JSON strings.

Protocol parse errors and method errors use the JSON-RPC `error` object. The API
does not publish a numeric biological/provider error-code catalog. Use method,
stage, target, message, and `recoverable` when deciding whether to retry.

