# rosetta-cli

A command line for [rosetta](https://github.com/sebrandon1/rosetta), the library that translates O-RAN O2IMS performance measures into PromQL against ACM Observability's Thanos, then turns the results back into O-RAN records. It's mainly for demos: everything except `eval` and `presence` runs offline.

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

`eval` sends read-only instant queries to a live Thanos query endpoint by default:

```sh
export ROSETTA_TOKEN=$(oc whoami -t)
./rosetta eval --tier0 --cluster spoke-1 \
  --thanos-url https://<thanos-query-route> --ca-file hub-ca.pem
```

To query a time range instead, give all three flags together. Use RFC3339 timestamps for `--start` and `--end` and a positive Go duration for `--step`. The grid starts at `--start` and includes `--end` if it falls on a step. Use millisecond precision or coarser; the CLI limits the grid to 11,000 points per series.

```sh
./rosetta eval clusterCpuCapacityCores --cluster spoke-1 --thanos-url http://localhost:9090 \
  --start 2026-01-01T10:00:00Z --end 2026-01-01T11:00:00Z --step 5m
```

The summary includes the requested range and step. JSON output keeps its existing shape.

For interval reporting, add `--stream` to print one JSON record per line as each measure's query completes; the outcome summary goes to stderr so stdout stays pipeable. `--concurrency N` runs up to N queries at once (default 1):

```sh
./rosetta eval --all --cluster spoke-1 --thanos-url http://localhost:9090 \
  --concurrency 8 --stream > records.ndjson
```

By default, resource IDs in the output are built from series labels (`class/cluster/node`). With `--o2ims-url`, they come from the hub's O2IMS cluster and inventory APIs, the same as a real deployment:
- A NodeCluster is matched by cluster name.
- A node is the ClusterResource named by the series' `instance` or `node` label.
- A series with no inventory match is reported as an `UNRESOLVED_IDENTITY` diagnostic.
- The summary ends with the ACM `clusterID` cross-check against `nodeClusterId`.

```sh
export ROSETTA_O2IMS_TOKEN=$(oc -n oran-o2ims create token test-client --duration=1h)
./rosetta eval --tier0 --cluster spoke-1 --thanos-url http://localhost:9090 \
  --o2ims-url https://localhost:8443 --o2ims-inventory-url https://localhost:8444 --insecure-skip-verify
```

`--o2ims-inventory-url` is only needed when the inventory server is reached apart from the cluster server, for example through a second port-forward. The URLs can also come from `$ROSETTA_O2IMS_URL` and `$ROSETTA_O2IMS_INVENTORY_URL`. `--ca-file` and `--insecure-skip-verify` apply to both Thanos and O2IMS.

## Presence check

`presence` asks Thanos which catalog measures have source metrics on the given clusters. It lists the measures that are `ABSENT`, `NOT_RUNNABLE` or `QUERY_FAILED`, names the missing source metrics, and counts each status. Add `--all` to list every measure.

```sh
./rosetta presence --cluster spoke-1 --cluster local-cluster --thanos-url http://localhost:9090
```

The lookback defaults to three forwarding intervals. Set it with `--lookback 30m`.

## Thanos query options

`eval` and `presence` ask Thanos for raw data and fail a query rather than accept a partial answer. Two flags change that:
- `--max-source-resolution auto` (or a duration such as `5m`) allows downsampled data.
- `--partial-response` accepts partial answers. These show up as `QUERY_WARNING` diagnostics.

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
