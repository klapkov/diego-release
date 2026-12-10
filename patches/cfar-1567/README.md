# CFAR-1567 source port

This port adds `containers.runtime_memory_overhead_mb` to Diego v2.138.0.
The default is zero. Rep adds the configured MiB allowance to limited LRP
and task allocations. Executor removes that allowance from reported memory
quota and scales memory usage in both emitted and cached application metrics.
Rep advertises the allowance in its cell state, and the auctioneer adds it when
it scores and reserves memory-limited LRPs and tasks. Proxy allowance still
applies only to LRPs.

With runtime allowance set to zero, the original allocation, task ordering,
and proxy-metrics paths remain active. Diego does not change Garden/Kata's
runtime memory configuration. The Garden/Kata fork is maintained separately.

## Source identity

[source-pins.yaml](source-pins.yaml) records the upstream bases, local commits,
reviewed CFAR-1567 references, and deliberate port differences. The release
origin is `https://github.com/klapkov/diego-release`. The local branch is
`cfar-1567-runtime-memory-v2138`.

The release keeps its upstream Rep and Executor gitlinks. The patch files
carry all Rep and Executor source changes, including tests. Auctioneer changes
are in this release tree under `src/code.cloudfoundry.org/auction`. This avoids gitlinks to unpublished
objects. The prepared local checkout already contains the corresponding source
commits in its Rep and Executor repositories.

## Apply the source to a fresh checkout

Run these commands from the release root after checking out this branch.
The preflight checks require clean Rep and Executor sources at the recorded
upstream pins. Do not reapply the patches to the prepared checkout.

```sh
git submodule update --init --recursive
git -C src/code.cloudfoundry.org/executor apply --check "$PWD/patches/cfar-1567/executor.patch"
git -C src/code.cloudfoundry.org/rep apply --check "$PWD/patches/cfar-1567/rep.patch"
git -C src/code.cloudfoundry.org/executor apply "$PWD/patches/cfar-1567/executor.patch"
git -C src/code.cloudfoundry.org/rep apply "$PWD/patches/cfar-1567/rep.patch"
git -C src/code.cloudfoundry.org/rep apply --check "$PWD/patches/cfar-1567/rep-cellstate.patch"
git -C src/code.cloudfoundry.org/rep apply "$PWD/patches/cfar-1567/rep-cellstate.patch"
```

Apply `rep-cellstate.patch` after `rep.patch`.

The patch files are required build inputs. A checkout of the release commit
alone contains the BOSH property but still references upstream source.

## Validation on 2026-11-18

Tests used Go 1.27.1 on macOS arm64 with the release's vendored dependencies.

| Check | Result |
| --- | --- |
| `go test -v ./executor/containermetrics ./rep/auctioncellrep` from `src/code.cloudfoundry.org` | PASS: 27 existing metrics specs, 9 metrics table cases, 67 auction/allocation specs |
| `ruby -ripaddr -rrspec -e 'exit RSpec::Core::Runner.run(ARGV)' -- spec/rep_template_spec.rb` from the release root | PASS: 14 examples |
| `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o /path/to/rep ./rep/cmd/rep` from `src/code.cloudfoundry.org` | PASS: statically linked Linux amd64 ELF |
| Replay both patch files against the upstream bases in temporary Git indexes | PASS: both trees exactly match the local source commits |
| `go test ./executor/initializer` | 30 pass, 7 fail because unchanged TLS fixtures expired on 2026-09-12 |
| `go test ./rep/cmd/rep` | Blocked before all 61 integration specs: PostgreSQL unavailable at localhost:5432 |

Coverage includes zero allowance with existing Garden/Kata-reported quotas,
proxy-enabled and proxy-disabled LRPs, tasks, unlimited allocations, shared
admission capacity, executor failures, and byte units in emitted and cached
metrics. The BOSH template rejects negative allowance values.

The direct Ruby command uses installed RSpec and BOSH template-test gems.
`bundle check` reports missing locked RuboCop and parser dependencies on this
host. `-ripaddr` supplies the standard library dependency expected by the
existing Rep template.

## Auctioneer capacity accounting, 2026-12-10

| Check | Result |
| --- | --- |
| `go test ./auction/... ./rep ./rep/auctioncellrep ./executor/containermetrics` from `src/code.cloudfoundry.org` | PASS, including the auction simulation suite |
| Negative control: new `auctionrunner` specs against the previous `cell.go` | 5 specs fail as expected; zero-allowance and unlimited-container specs pass both ways |
| `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build` of `rep/cmd/rep` and `auctioneer/cmd/auctioneer` | PASS |
| Replay `rep.patch` then `rep-cellstate.patch` against the upstream Rep base | PASS: tree matches the local source commit |

The new `CellState` field has no JSON tag, like the neighbouring proxy field.
Older auctioneers ignore it; older Reps omit it and the auctioneer treats it as
zero. The auctioneer still charges the proxy allowance only when scoring LRPs,
as upstream does.

## Remaining work

Full BOSH release packaging and runtime validation with the Garden/Kata fork
have not run. Release publication requires either applying these source
patches during the build or publishing the source commits and updating the
gitlinks in a separate change.
