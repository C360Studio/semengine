package rule

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/c360studio/semengine/pkg/errs"
)

// reconcileSettings are the body keys a reconcile_predicates action reads
// beside the core keys.
type reconcileSettings struct {
	Subject   string `json:"subject"`
	Predicate string `json:"predicate"`
	Object    string `json:"object"`
	Contract  string `json:"projection_contract"`
	Group     string `json:"projection_group"`
}

// decodeReconcile is the one reading of a reconcile_predicates action's
// body, for Check, Run and the pack's projection contracts alike. It refuses,
// classified invalid, a value of the wrong JSON type, an empty contract,
// group or predicate, and a predicate that is not a literal: a predicate is
// never filled.
func decodeReconcile(body json.RawMessage) (reconcileSettings, error) {
	var settings reconcileSettings
	if err := json.Unmarshal(body, &settings); err != nil {
		return reconcileSettings{}, errs.Classified(errs.ErrorInvalid, fmt.Errorf("reconcile_predicates action: %w", err))
	}
	refuse := func(cause string) (reconcileSettings, error) {
		return reconcileSettings{}, errs.Classified(errs.ErrorInvalid, errors.New("reconcile_predicates action "+cause))
	}
	switch {
	case strings.TrimSpace(settings.Contract) == "":
		return refuse("has no projection_contract")
	case strings.TrimSpace(settings.Group) == "":
		return refuse("has no projection_group")
	case strings.TrimSpace(settings.Predicate) == "":
		return refuse("has no predicate")
	case strings.Contains(settings.Predicate, "$"):
		return refuse(fmt.Sprintf("predicate %q must be a literal; a predicate is never filled", settings.Predicate))
	}
	return settings, nil
}
