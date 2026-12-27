package graphgateway

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/parser"
	"github.com/vektah/gqlparser/v2/validator"
	"github.com/vektah/gqlparser/v2/validator/rules"
)

//go:embed schema.graphql
var schemaSDL string

// schema is the gateway's contract: every answer is projected through it.
var schema = gqlparser.MustLoadSchema(&ast.Source{Name: "schema.graphql", Input: schemaSDL})

// maxQueryTokens is the most tokens (names, numbers, strings, punctuation and comments) a query may hold. The
// check against the schema and the reading of the selection do work that grows with it, and neither can be
// cancelled. Raising it accepts more queries; lowering it refuses queries that were answered.
const maxQueryTokens = 250

// request is a GraphQL request body.
type request struct {
	Query         string         `json:"query"`
	OperationName string         `json:"operationName"`
	Variables     map[string]any `json:"variables"`
}

// response is a GraphQL response body. Data is the encoded data entry; it is nil, and absent from the body, only when
// the request was refused; an executed request answers data even when it is empty (all root fields skipped). Extensions
// holds damagedEntities only when a root field was answered from a reply that left damaged entities out; it is
// absent otherwise. tooLarge reports that building Data or Errors stopped at the size limit: the answer is the size
// refusal, and what the response holds is not answered.
type response struct {
	Data       json.RawMessage `json:"data,omitempty"`
	Errors     gqlerror.List   `json:"errors,omitempty"`
	Extensions map[string]any  `json:"extensions,omitempty"`
	tooLarge   bool
}

// dataStart and dataEnd are the least a body holds around its data.
const dataStart, dataEnd = `{"data":`, "}\n"

// encode returns the HTTP body in the parts it is written in. Data is not copied: it can be as large as the limit.
func (r response) encode() [][]byte {
	// The error is dropped because these are strings and whole numbers, which always encode.
	rest, _ := json.Marshal(response{Errors: r.Errors, Extensions: r.Extensions})
	rest = append(rest, '\n')
	if r.Data == nil {
		return [][]byte{rest}
	}
	if len(r.Errors) == 0 && len(r.Extensions) == 0 {
		return [][]byte{[]byte(dataStart), r.Data, []byte(dataEnd)}
	}
	rest[0] = ','
	return [][]byte{[]byte(dataStart), r.Data, rest}
}

// resolver answers one root field from its coerced arguments. It returns a value keyed by the schema's field names:
// map[string]any for an object, []any for a list, and for a scalar a string (String), int (Int), float64 (Float),
// bool (Boolean), uint64 (Uint64) or any JSON-encodable value (JSON). Keys the selection does not name are dropped.
// damaged is the reply's count of damaged entities (stored values the graph refuses to read) its producer left out
// of the value, 0 when none or when the reply carries no envelope.
type resolver func(ctx context.Context, args map[string]any) (value any, damaged int, err error)

// execute answers one request, building an answer of at most limit bytes. refused reports a request turned away before
// any resolver ran (the caller answers HTTP 400): it holds more than maxQueryTokens tokens, does not parse, fails
// validation against the schema, is not a query, asks for introspection or names more than one root field besides
// __typename. Otherwise the root field is resolved and projected by its selection; a resolver error or a reply not
// fitting the schema leaves that field null with an error at its path, and a refused argument leaves no data. The
// answer's extensions.damagedEntities is the reply's damaged count, absent at 0 and when the field is null.
//
// The field is resolved before any data is written, so a refused argument is answered whatever else the query selects.
// The data is then written in the order of the selection. If the limit is reached first the response is tooLarge, even
// if a later value would not have fitted the schema.
func execute(ctx context.Context, resolvers map[string]resolver, req request, limit int) (resp response, refused bool) {
	op, vars, refusal := prepare(req, limit)
	if len(refusal) > 0 {
		return response{Errors: refusal}, true
	}
	selection := collect(op.SelectionSet, "Query", vars)
	var reply any
	var damaged int
	for _, c := range selection {
		if c.name == "__typename" {
			continue
		}
		path := ast.Path{ast.PathName(c.key)}
		resolve, ok := resolvers[c.name]
		if !ok {
			resp.Errors = gqlerror.List{gqlerror.ErrorPathf(path, "%s has no resolver", c.name)}
			continue
		}
		var err error
		if reply, damaged, err = resolve(ctx, c.fields[0].ArgumentMap(vars)); err != nil {
			resp.Errors = gqlerror.List{{Err: err, Message: err.Error(), Path: path}}
		}
		var argument *argumentError
		if errors.As(err, &argument) {
			return resp, false
		}
	}
	data := projection{vars: vars, limit: limit - len(dataStart) - len(dataEnd)}
	err := data.object(selection, "Query", func(c collected) error {
		if len(resp.Errors) > 0 {
			return data.write("null")
		}
		start := len(data.encoded)
		err := data.value(c.fields[0].Definition.Type, c.fields, reply, ast.Path{ast.PathName(c.key)})
		var unfit *gqlerror.Error
		if errors.As(err, &unfit) {
			resp.Errors = gqlerror.List{unfit}
			data.encoded = data.encoded[:start]
			return data.write("null")
		}
		// Only a reply that was answered counts: a field left null shows nothing from its reply.
		if damaged > 0 {
			resp.Extensions = map[string]any{"damagedEntities": damaged}
		}
		return err
	})
	resp.Data, resp.tooLarge = data.encoded, err != nil
	return resp, false
}

// prepare parses the request, validates it against the schema and coerces its variables, refusing a query of more
// than maxQueryTokens tokens before it is validated, an unnamed pick among several operations, any operation but a
// query, introspection and a second root field. A list of errors that would make a body larger than limit is replaced
// by the size refusal.
func prepare(req request, limit int) (*ast.OperationDefinition, map[string]any, gqlerror.List) {
	doc, err := parser.ParseQueryWithTokenLimit(&ast.Source{Input: req.Query}, maxQueryTokens)
	if err != nil {
		return nil, nil, gqlerror.List{gqlerror.WrapIfUnwrapped(err)}
	}
	if list := validate(doc, limit); len(list) > 0 {
		return nil, nil, list
	}
	op := doc.Operations.ForName(req.OperationName)
	if op == nil && req.OperationName == "" {
		return nil, nil, refuse("the document holds %d operations; name one with operationName", len(doc.Operations))
	}
	if op == nil {
		return nil, nil, refuse("the document holds no operation %q", req.OperationName)
	}
	if op.Operation != ast.Query {
		return nil, nil, refuse("%s is not served: the gateway is read-only", op.Operation)
	}
	vars, err := validator.VariableValues(schema, op, req.Variables)
	if err != nil {
		return nil, nil, gqlerror.List{gqlerror.WrapIfUnwrapped(err)}
	}
	var fields []string
	for _, c := range collect(op.SelectionSet, "Query", vars) {
		switch {
		case c.name == "__typename":
		case strings.HasPrefix(c.name, "__"):
			return nil, nil, refuse("introspection is not served: %s", c.name)
		case c.key == c.name:
			fields = append(fields, c.name)
		default:
			fields = append(fields, c.key+": "+c.name)
		}
	}
	if len(fields) > 1 {
		return nil, nil, refuse("one root field per request besides __typename; got %s",
			strings.Join(fields, ", "))
	}
	return op, vars, nil
}

// validate checks doc against the schema with every default rule. A name of any length is one token and each error
// repeats it, so the list is counted as it grows, as it will be encoded: past limit the rules' errors are no longer
// built, and the size refusal is returned.
func validate(doc *ast.QueryDocument, limit int) gqlerror.List {
	size := len(`{"errors":[]}`) // and the newline, less the comma the first error does not need
	valid := true
	counted := rules.NewDefaultRules()
	for name, rule := range counted.GetInner() {
		counted.ReplaceRule(name, func(observers *validator.Events, report validator.AddErrFunc) {
			rule(observers, func(options ...validator.ErrorOption) {
				valid = false
				if size > limit {
					return
				}
				report(append(options, func(err *gqlerror.Error) {
					encoded, _ := json.Marshal(err)
					size += len(encoded) + len(",")
				})...)
			})
		})
	}
	list := validator.ValidateWithRules(schema, doc, counted)
	if !valid && size > limit {
		return sizeRefusal(limit)
	}
	return list
}

// sizeRefusal is the one error answered in place of an answer larger than limit.
func sizeRefusal(limit int) gqlerror.List {
	return refuse("the answer would be larger than max_response_bytes, %d; ask for less", limit)
}

func refuse(format string, args ...any) gqlerror.List {
	return gqlerror.List{gqlerror.Errorf(format, args...)}
}

// collected is one response key and the fields that answer it: one field written more than once merges.
type collected struct {
	key, name string
	fields    []*ast.Field
}

// collect gathers the fields a selection set asks of typeName, through fragments, honouring @skip and @include, in
// the order they are first named. It reads a fragment once however often the selection names it: fragments that
// each name the next several times would otherwise multiply the work with every one. The schema has object types only, so a fragment applies when its type
// condition is absent or names typeName.
func collect(set ast.SelectionSet, typeName string, vars map[string]any) []collected {
	var out []collected
	read := map[string]bool{}
	var walk func(ast.SelectionSet)
	walk = func(set ast.SelectionSet) {
		for _, s := range set {
			switch s := s.(type) {
			case *ast.Field:
				if !included(s.Directives, vars) {
					continue
				}
				i := len(out)
				for j := range out {
					if out[j].key == s.Alias {
						i = j
					}
				}
				if i == len(out) {
					out = append(out, collected{key: s.Alias, name: s.Name})
				}
				out[i].fields = append(out[i].fields, s)
			case *ast.InlineFragment:
				if included(s.Directives, vars) && (s.TypeCondition == "" || s.TypeCondition == typeName) {
					walk(s.SelectionSet)
				}
			case *ast.FragmentSpread:
				if included(s.Directives, vars) && s.Definition.TypeCondition == typeName && !read[s.Name] {
					read[s.Name] = true
					walk(s.Definition.SelectionSet)
				}
			}
		}
	}
	walk(set)
	return out
}

func included(directives ast.DirectiveList, vars map[string]any) bool {
	if d := directives.ForName("skip"); d != nil && d.ArgumentMap(vars)["if"] == true {
		return false
	}
	if d := directives.ForName("include"); d != nil && d.ArgumentMap(vars)["if"] != true {
		return false
	}
	return true
}

// errTooLarge ends a projection at the first write that would pass its limit.
var errTooLarge = errors.New("the answer is larger than its limit")

// projection writes a resolved value as JSON, as the selection asks for it. It is written encoded rather than built
// as maps first because its length is then the size of the answer, and because aliases can ask for far more than the
// value holds.
type projection struct {
	vars    map[string]any
	limit   int
	encoded []byte
}

func (p *projection) write(text string) error {
	if len(text) > p.limit-len(p.encoded) {
		return errTooLarge
	}
	p.encoded = append(p.encoded, text...)
	return nil
}

// object writes one object of typeName: each key of selection in order, with __typename from the schema and every
// other value written by field.
func (p *projection) object(selection []collected, typeName string, field func(collected) error) error {
	if err := p.write("{"); err != nil {
		return err
	}
	for i, c := range selection {
		start := `"`
		if i > 0 {
			start = `,"`
		}
		// A response key is a GraphQL name, which JSON writes as it is.
		if err := p.write(start + c.key + `":`); err != nil {
			return err
		}
		if c.name == "__typename" {
			if err := p.write(`"` + typeName + `"`); err != nil {
				return err
			}
			continue
		}
		if err := field(c); err != nil {
			return err
		}
	}
	return p.write("}")
}

// value writes a resolved value by its schema type and the selections of fields: exactly the selected names, under
// their response keys. A value that does not fit the type is a *gqlerror.Error naming its path, found before the
// value is counted; the only other error is errTooLarge.
func (p *projection) value(typ *ast.Type, fields []*ast.Field, v any, path ast.Path) error {
	if v == nil {
		if typ.NonNull {
			return misfit(path, "is null, but %s is non-null", typ)
		}
		return p.write("null")
	}
	if typ.Elem != nil {
		items, ok := v.([]any)
		if !ok {
			return misfit(path, "is %T, but %s is a list", v, typ)
		}
		if err := p.write("["); err != nil {
			return err
		}
		for i, item := range items {
			if i > 0 {
				if err := p.write(","); err != nil {
					return err
				}
			}
			if err := p.value(typ.Elem, fields, item, append(path[:len(path):len(path)], ast.PathIndex(i))); err != nil {
				return err
			}
		}
		return p.write("]")
	}
	def := schema.Types[typ.NamedType]
	if def.Kind == ast.Scalar {
		encoded, err := json.Marshal(v)
		if err != nil || !fitsScalar(def.Name, v) {
			return misfit(path, "is %T, which is not a %s", v, def.Name)
		}
		return p.write(string(encoded))
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return misfit(path, "is %T, but %s is an object", v, def.Name)
	}
	var below ast.SelectionSet
	for _, f := range fields {
		below = append(below, f.SelectionSet...)
	}
	return p.object(collect(below, def.Name, p.vars), def.Name, func(c collected) error {
		return p.value(def.Fields.ForName(c.name).Type, c.fields, obj[c.name], append(path[:len(path):len(path)], ast.PathName(c.key)))
	})
}

// fitsScalar reports whether v, which encodes as JSON, is a value of the scalar name.
func fitsScalar(name string, v any) bool {
	switch name {
	case "String":
		_, ok := v.(string)
		return ok
	case "Int":
		n, ok := v.(int)
		return ok && n >= math.MinInt32 && n <= math.MaxInt32
	case "Float":
		f, ok := v.(float64)
		return ok && !math.IsNaN(f) && !math.IsInf(f, 0)
	case "Boolean":
		_, ok := v.(bool)
		return ok
	case "Uint64":
		_, ok := v.(uint64)
		return ok
	case "JSON":
		return true
	}
	return false
}

func misfit(path ast.Path, format string, args ...any) *gqlerror.Error {
	return gqlerror.ErrorPathf(path, "reply does not fit the schema at %s: %s", path, fmt.Sprintf(format, args...))
}
