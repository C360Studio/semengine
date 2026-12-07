# Tasks: follower-shared-blocks

One PR. Gates per code task: `task verify` on a clean tree. Tests first, each seen to fail (a new symbol's test fails
to build) before the code.

## 1. Approval and order

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.
- [x] 1.2 Merge `origin/main` once #879 and #880 have merged; re-read every premise below against the merged tree and
  correct its line numbers here. Merged at `0f0d1516` (no conflict); 3.2 and 3.3's premises are its line numbers.
  #879 had moved graph-index's and graph-embedding's outputs into code (`ownedOutputs`) and refused `ports.outputs`,
  which this change leaves as it is; their input checks, defaults and verb loops were unchanged. Check:
  `task spec:check`.

## 2. Shared pieces

- [x] 2.1 `component.DecodeConfig` and `TestDecodeConfig`: an undefined key named; `{"Port":7}` naming `Port` and
  `port`; data after the object; a wrong type; nil and non-pointer targets invalid without panic; empty input leaves the
  target; every refusal `errs.IsInvalid`; one boundary case, a key in another letter case inside a slice element, is
  not refused as a case mismatch. The doc comment and README § Decoding a configuration state the boundary (no case
  check inside slices or arrays, promoted embedded fields, or custom-decoded values such as `ports`) and when to use
  `SafeUnmarshal` instead; the ledger `component` contract gains it. Premises: `component/port_codec.go:215-227`,
  `component/validation.go:174-221`, `internal/keycase/keycase.go:26-29`, `service/service_configs.go:136-151`,
  `component/README.md:285-299`, `docs/admission-ledger.yaml:2490`. Check: `task verify`.
- [x] 2.2 `graph.DecodeQueryRequest` and `TestDecodeQueryRequest`: unknown key, malformed JSON and trailing data each
  class invalid, code `invalid_request`, naming what was refused; the ledger `graph` contract gains it. Premises:
  `processor/graph-lexical/query.go:137-153`, `graph/exact_entity.go:72`, `graph/mutation_responses.go:41`,
  `docs/admission-ledger.yaml:2132`. Check: `task verify`.
- [x] 2.3 `follower.InputPort`, `follower.CheckInputs`, the wait default and negative refusal. Tests: `TestCheckInputs`
  (the cases of the spec delta, `admit` accepting a store read), `TestStartupWaitDefaults`, and
  `TestOpenRefusesMissingInputs` gaining a negative attempts and interval. Premises: `graph/follower/follower.go:76-88,
  163-189`, `internal/resource/watcher.go:66-85`, `processor/graph-lexical/config.go:73-93`,
  `processor/graph-embedding/config.go:78-107`. Check: `task verify`.
- [x] 2.4 `follower.ServeQueries`. Tests in `graph/follower/follower_integration_test.go`:
  `TestServeQueriesServesTheDeclaredVerbs` and `TestServeQueriesRefusesAMissingHandler`, and in `serve_test.go`
  `TestServeQueriesReturnsSubscriptionsMadeBeforeAFailure` (spec delta scenarios; the last proves a subscribe failure
  part way returns the error with every handle already made, so cleanup drains them; `notes/2.3-2.4.md`). The
  package comment and the ledger `graph/follower` contract name the three new functions and the wait default.
  Premises: `processor/graph-lexical/query.go:27-51`, `natsclient/request.go:232-245`, `graph/query_verbs.go:75`,
  `docs/admission-ledger.yaml:3710`. Check: `task verify`.

## 3. Adopters

- [x] 3.1 graph-lexical onto all five pieces; its default startup lines go. Test first:
  `TestConfigRefusesKeyInAnotherCase`. Kept passing: `TestConfigRefusesUnknownKey`,
  `TestConfigRefusesDataAfterTheObject`, `TestConfigRefusesPortsItDoesNotRead`,
  `TestGraphLexicalServesExactlyTheDeclaredVerbs`. Premises: `processor/graph-lexical/query.go:19-51,137-153`,
  `config.go:39-40,64-69,73-145`, `component.go:184-191`. Check: `task verify`.
- [x] 3.2 graph-index onto `ServeQueries`, `DecodeConfig`, `CheckInputs`, `InputPort` and the wait default. Tests
  first: `TestConfigRefusesKeyInAnotherCase`; `TestConfigRefusesInputsTheFollowerDoesNotRead` gains a second full
  watch; `TestConfigPresentPortsUsedAsWritten` takes `CheckInputs`'s message; `TestConfigDefaults` reads an unset wait as
  zero. Kept passing: `TestGraphIndexServesExactlyTheDeclaredVerbs`. Premises: `processor/graph-index/query.go:35-74`,
  `config.go:23-26,30-60,71-95`, `component.go:105-150,246-253,298-300`. Check: `task verify`.
- [x] 3.3 graph-embedding onto all five pieces, `admit` accepting a store read. Tests first:
  `TestConfigRefusesKeyInAnotherCase`; `TestConfigRefusesInputsTheFollowerDoesNotRead` gains a second full watch;
  `TestConfigStartupWait` asserts the set values pass through and zero stays zero. Kept passing:
  `TestHandlersDecodeStrictly`, `TestVerbsServeTableSubjects`. Premises: `processor/graph-embedding/query.go:19-52,
  220-232`, `config.go:40-42,47-107,110-145`, `component.go:124-158,334-341,444-446`. Check: `task verify`.

## 4. Docs, issues, review, archive

- [x] 4.1 `component/README.md` § New component checklist and the developer contract's shared-helper table (both from
  #880) name the pieces; `docs/repository-map.md:73,90,92,93`; the three components' README configuration sections
  name the letter-case refusal. Check: `task docs:check`; `task verify`.
- [x] 4.2 File, linked from a PR comment without a closing keyword: the adoption tracking issue (graph-clustering
  `config.go:88-108,134-139,181-190`; rule `config.go:70-71,218-225`; graph-query `query.go:116-140,361-371`;
  graph-ingest `component.go:218-236`, `query.go:40-64`, `canonical_mutations.go:469-480`; graph-gateway
  `config.go:111-126`; objectstore `component.go:205-218`), and the defect: graph-index's six and graph-ingest's four
  lenient request decodes (`processor/graph-index/query.go:134,269,315,480,511,649`,
  `processor/graph-ingest/query.go:74,118,290`, `applied_sequence.go:29`). Also, once #879 has settled how a
  configuration that still lists a code-declared port is handled, the code-declared follower-input question (design
  Open Question 2); filing it authorizes no implementation and does not widen the milestone. Check: all three issue
  URLs in the comment. Filed in `backlog`: #887 (lenient decodes), #888 (adoption), #889 (code-declared inputs).
- [x] 4.3 Review round 1 (REQUEST CHANGES at `df0954a8`, PR comment 7470025359), finding 1: the letter-case check
  stops at a value that decodes itself (`json.Unmarshaler`, either receiver), so keys inside `ports` keep their
  decoder's behaviour; `internal/keycase.Check` takes the self-decoding types a caller has it enter, and `config` names
  `types.ServiceConfig`, whose decoder reads the same tagged fields. Tests first: keycase's self-decoding cases and
  `TestCheckEntersANamedSelfDecodingType`, `TestDecodeConfig`'s custom-decoder and `PortConfig` case, and
  `TestConfigPortsKeysKeepTheirDecoder` in graph-lexical, graph-index and graph-embedding, each seen to fail first.
  Check: `task verify`.
- [x] 4.4 Review round 1, finding 2: the subscription loop is in `ServeQueries` itself, with no substitutable subscribe
  function. `TestServeQueriesReturnsSubscriptionsMadeBeforeAFailure` drives the public `ServeQueries` and a real
  client against a loopback server that withholds the second subscription's PONG while the test ends the setup
  context; it asserts the context error, the first subscription, no later SUB, and that the subscription drains.
  Check: `task verify`.
- [x] 4.5 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `e555c8ec` by codex (gpt-6-astra, high): <https://github.com/C360Studio/semengine/pull/881#issuecomment-7470935989>
- [x] 4.6 Archive: `openspec archive follower-shared-blocks` and spec sync in one documents-only commit. Check:
  `task spec:check`.
