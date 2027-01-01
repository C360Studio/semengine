# Proposal: tls-loaders-284

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:709d886036b9

Track: `design`: it adds two requirements to one capability, `security-config`, and edits an existing one. Package:
`internal/tlsutil`, which becomes `pkg/tlsutil`. Closes #284. Design: `design.md`. No gate file changes.

## Why

SemEngine hands every component a product writes the operator's TLS settings, but not the code that applies them. That
code is in a package only SemEngine can import. A product that opens its own port, or calls another server, has to
write it again, including the rule that a client without a certificate is refused. A mistake there leaves a port open
that the operator believes is closed.

In SemStreams, two components that SemEngine leaves to products called this code. The owner's rule of 2026-10-12 (#190)
makes such code part of what the framework offers. It was made internal before that rule existed.

## Who would use it today

Nobody has asked for it, and no consumer reads the TLS settings its components receive. Two could use it:

- SemSparql has its own copy of the server half, built from command-line flags.
- SemConnect's gateway opens its own port without TLS, whatever the operator's settings say. It still runs on SemStreams.

SemSource, SemTeams, SemBoids, SemMachina and SemVocab have no TLS code. BBOps has some, in a part of its repository we
may not inventory, so it was not read.

## What changes

- A product can import `pkg/tlsutil` and call two functions: one turns the server settings into a Go TLS
  configuration, the other the client settings. What they accept and refuse does not change.
- The security documentation says so, in place of telling products to write their own.

## Who notices

- No existing program or configuration. Nothing outside SemEngine can import the package today.
- SemEngine must keep both functions from the release that carries them.

This does not decide how a product adds authentication to the servers SemEngine runs; #84 holds that question.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The code becomes public** (recommended). The rule says so, and you named the TLS loaders in this milestone. The
  other option is to leave it internal until a consumer asks. That adds nothing to maintain, and it can be made public
  later without breaking anyone. But it needs a written exception to the rule, and each product that needs TLS before
  then writes its own.
- **Both functions, not one** (recommended). Each had a caller in the SemStreams components left to products. The other
  option is the server half alone, the one a consumer has copied; the client settings would still reach products with
  nothing to apply them.
- **The package moves to the path it had in SemStreams** (recommended). One copy, one name. One other option folds it
  into the package that holds the settings, which today reads no files. The other keeps the internal package and adds
  a public one that calls it: two names for one thing.
- **The functions keep their present behaviour** (recommended). With server TLS and mTLS both off, the server function
  returns no configuration and no error, which means "serve plain HTTP". The other option is an error there, which every
  caller would have to tell apart from a real one.
