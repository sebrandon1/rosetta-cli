# rosetta-cli

A command line for [rosetta](https://github.com/sebrandon1/rosetta), the library that translates O-RAN O2IMS performance measures into PromQL against ACM Observability's Thanos, then turns the results back into O-RAN records. It's mainly for demos: everything except `eval` runs offline.

```sh
make build

./rosetta demo                    # Tier-0 measures on spoofed Thanos data: records + outcome summary
./rosetta demo --all              # all 308 catalog measures: which produce records, which are refused and why
./rosetta catalog --search memory # browse the catalog and see which measures can run
./rosetta render clusterCpuCapacityCores --cluster spoke-1
#   sum by (cluster) (cluster:capacity_cpu_cores:sum{cluster="spoke-1"})
./rosetta demo --compare          # sequential vs concurrent on the same request: wall time, records, unique queries
./rosetta overrides               # rosetta's changes to the PR #5313 catalog, with lab evidence
```

Every command takes `-o json`.

## Live evaluation

`eval` sends read-only instant queries to a live Thanos query endpoint:

```sh
export ROSETTA_TOKEN=$(oc whoami -t)
./rosetta eval --tier0 --cluster spoke-1 \
  --thanos-url https://<thanos-query-route> --ca-file hub-ca.pem
```

For interval reporting, add `--stream` to print one JSON record per line as each measure's query completes; the outcome summary goes to stderr so stdout stays pipeable. `--concurrency N` runs up to N queries at once (default 1):

```sh
./rosetta eval --all --cluster spoke-1 --thanos-url http://localhost:9090 \
  --concurrency 8 --stream > records.ndjson
```

Resource IDs in the output are built from series labels (`class/cluster/node`). A real deployment would resolve them through the O2IMS inventory instead.

## Development

```sh
make test     # unit tests (CI runs this)
make lint
make demo     # build and run the offline demo
```

The CLI uses [go-toolbox](https://github.com/sebrandon1/go-toolbox):
- `cobrautil`: signal-aware execution, version, completion.
- `cliout`: tables, JSON, format checks.
- `confkit`: environment variables.
- `httpx`: TLS and timeouts.
