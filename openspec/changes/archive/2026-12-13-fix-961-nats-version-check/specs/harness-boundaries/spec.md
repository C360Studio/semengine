# Delta: harness-boundaries

## MODIFIED Requirements

### Requirement: One image pin

The NATS image SHALL be spelled only in `internal/harness/natsfixture/nats-image` as `nats:<tag>@sha256:<digest>`;
natsfixture SHALL embed that file, SHALL refuse a reference without `@sha256:<digest>` before any Docker call, and
`scripts/doctor.sh` SHALL read that file. The tag SHALL begin with the nats-server version `go.mod` requires, less its
`v`; a test SHALL fail, naming both files and each side's version or read error, when they differ or either cannot be
read.

#### Scenario: Digest pin ignores tag movement

- **WHEN** another repository re-pulls the mutable `nats:2.15.3-alpine` tag
- **THEN** natsfixture's containers still run the image the pin's digest names, because the pin is a digest reference
  and natsfixture refuses one without a digest

#### Scenario: go.mod raised without the image

- **WHEN** `go.mod` requires `github.com/nats-io/nats-server/v2 v2.15.4` and the pin's tag is `2.15.3-alpine`
- **THEN** the test fails and names `2.15.4` from `go.mod` and `2.15.3` from the pin file
