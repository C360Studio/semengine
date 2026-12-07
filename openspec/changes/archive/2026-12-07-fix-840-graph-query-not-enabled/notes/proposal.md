# Notes: the proposal's "Why"

The proposal says a caller using `RequestWithRetryClassified` spends its whole retry budget on `spatial` and
`temporal`. That is not so: `RequestWithRetryClassified` retries only when no reply arrives, and classifies the reply
once one does (`natsclient/errors.go`, `RequestWithRetryClassified`; covered by
`TestIntegration_RequestWithRetryClassified_ErrorReplyIsNotRetried`). graph-query's transient `internal` refusal is a
reply, so that helper returns it after one attempt.

What the change does fix: the refusal's class told a caller to retry a request that cannot succeed, so a caller that
retries transient refusals itself (its own loop over `IsTransient`) spent its attempts on it; each request was one
more error in graph-query's `Health`; and each was a downstream request to a subject nothing serves. With the key off,
the refusal is invalid `not_enabled`, nothing is sent, and `Health` counts no error.

The proposal is left as approved, since it is fixed at the judged digest; this note corrects its rationale.
