package rule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// runUpdateKV fills the bucket, the key and every string of the payload,
// then writes the payload into the bucket at the key: merged into the stored
// document when merge is set, else replacing it. The filled bucket must be
// one no framework component owns and the filled key a literal KV key, or
// nothing is written.
func runUpdateKV(ctx context.Context, a Action, ec *ExecutionContext, out *ruleOutputs) error {
	var body struct {
		Bucket  string          `json:"bucket"`
		Key     string          `json:"key"`
		Payload json.RawMessage `json:"payload"`
		Merge   bool            `json:"merge"`
	}
	if err := json.Unmarshal(a.Body, &body); err != nil {
		return errs.Classified(errs.ErrorInvalid, err)
	}
	bucket, err := fill(ctx, ec, "bucket", body.Bucket)
	if err != nil {
		return err
	}
	key, err := fill(ctx, ec, "key", body.Key)
	if err != nil {
		return err
	}
	payload, err := fillPayload(ctx, ec, body.Payload)
	if err != nil {
		return err
	}
	if bucket == "" {
		return errs.Classified(errs.ErrorInvalid, errors.New("the action has no bucket to write to"))
	}
	if err := kvcatalog.CheckGenericWrite(bucket); err != nil {
		return err
	}
	if err := natsclient.ValidateKVLiteralKey(key); err != nil {
		return fmt.Errorf("key %q: %w", key, err)
	}
	if body.Merge {
		err = out.kv.merge(ctx, bucket, key, payload)
	} else {
		err = out.kv.put(ctx, bucket, key, payload)
	}
	if err != nil {
		return fmt.Errorf("write %s key %q: %w", bucket, key, err)
	}
	return nil
}

// fillPayload decodes an update_kv payload and fills every string in it, at
// any depth. Numbers are kept as written, so one past float64's exact range
// is stored unchanged. A missing or null payload is the empty document.
func fillPayload(ctx context.Context, ec *ExecutionContext, raw json.RawMessage) (map[string]any, error) {
	payload := map[string]any{}
	if len(raw) == 0 {
		return payload, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&payload); err != nil {
		return nil, errs.Classified(errs.ErrorInvalid, fmt.Errorf("payload: %w", err))
	}
	if payload == nil {
		return map[string]any{}, nil
	}
	if err := fillMap(ctx, ec, "payload", payload); err != nil {
		return nil, err
	}
	return payload, nil
}

// fillMap fills every string of m in place, naming each value by its path
// from field. Keys are visited in sorted order, so the value an error names
// is the same on every run.
func fillMap(ctx context.Context, ec *ExecutionContext, field string, m map[string]any) error {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		filled, err := fillValue(ctx, ec, field+"."+key, m[key])
		if err != nil {
			return err
		}
		m[key] = filled
	}
	return nil
}

// fillValue fills a string, and every string inside an object or a list; any
// other value is returned as it is.
func fillValue(ctx context.Context, ec *ExecutionContext, field string, v any) (any, error) {
	switch value := v.(type) {
	case string:
		return fill(ctx, ec, field, value)
	case map[string]any:
		return value, fillMap(ctx, ec, field, value)
	case []any:
		for i, item := range value {
			filled, err := fillValue(ctx, ec, field+"["+strconv.Itoa(i)+"]", item)
			if err != nil {
				return nil, err
			}
			value[i] = filled
		}
		return value, nil
	}
	return v, nil
}
