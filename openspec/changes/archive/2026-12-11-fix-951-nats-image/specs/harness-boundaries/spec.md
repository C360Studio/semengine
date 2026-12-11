# Delta: harness-boundaries

## MODIFIED Requirements

### Requirement: One image pin

The NATS image SHALL be spelled only in `internal/harness/natsfixture/nats-image` as `nats:<tag>@sha256:<digest>`;
natsfixture SHALL embed that file, SHALL refuse a reference without `@sha256:<digest>` before any Docker call, and
`scripts/doctor.sh` SHALL read that file.

#### Scenario: Digest pin ignores tag movement

- **WHEN** another repository re-pulls the mutable `nats:2.15.3-alpine` tag
- **THEN** natsfixture's containers still run the image the pin's digest names, because the pin is a digest reference
  and natsfixture refuses one without a digest
