package vocabulary

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

const amendPredicate = "ops.alert.status"

// registerInCode calls Register and returns its panic as an error, so a test
// can treat both ways of registering alike.
func registerInCode(name string, opts ...Option) error {
	if refusal := capturePanic(func() { Register(name, opts...) }); refusal != "" {
		return errors.New(refusal)
	}
	return nil
}

func registerInPack(specs ...PredicateSpec) error {
	return RegisterPack(PackSpec{Name: "amend-test", Predicates: specs})
}

// declaration is one set of predicate details, written for code and for a pack.
type declaration struct {
	code Option
	pack PredicateSpec
}

// nothing declares a predicate without details.
var nothing = declaration{code: func(*PredicateMetadata) {}}

// paths are the two ways a predicate reaches the registry.
var paths = map[string]func(declaration) error{
	"code": func(d declaration) error { return registerInCode(amendPredicate, d.code) },
	"pack": func(d declaration) error {
		spec := d.pack
		spec.Name = amendPredicate
		return registerInPack(spec)
	},
}

func amendProjection(valueIRI string) *ProjectionSpec {
	return &ProjectionSpec{Steps: []ProjectionStep{{
		PredicateIRI: "https://example.org/step", ValuePredicateIRI: valueIRI,
	}}}
}

// amendMetadata is what amendPredicate holds when only set has been given.
func amendMetadata(set func(*PredicateMetadata)) *PredicateMetadata {
	meta := &PredicateMetadata{Name: amendPredicate, Domain: "ops", Category: "alert"}
	set(meta)
	return meta
}

// predicateFields has one row per detail a registration can give. first is
// given first, and change contradicts it. A flag has no second value, so its
// row has no change. zero is the detail's empty value given in code; the alias
// and the projection have no option for one.
var predicateFields = []struct {
	key         string
	first       declaration
	want        func(*PredicateMetadata)
	stored      string
	change      *declaration
	refused     string
	zero        Option
	refusedZero string
}{
	{
		key:    "description",
		first:  declaration{WithDescription("first"), PredicateSpec{Description: "first"}},
		want:   func(m *PredicateMetadata) { m.Description = "first" },
		stored: `"first"`,
		change: &declaration{WithDescription("second"), PredicateSpec{Description: "second"}}, refused: `"second"`,
		zero: WithDescription(""), refusedZero: `""`,
	},
	{
		key:    "data_type",
		first:  declaration{WithDataType(DataTypeInt), PredicateSpec{DataType: DataTypeInt}},
		want:   func(m *PredicateMetadata) { m.DataType = DataTypeInt },
		stored: `"int"`,
		change: &declaration{WithDataType(DataTypeFloat), PredicateSpec{DataType: DataTypeFloat}}, refused: `"float"`,
		zero: WithDataType(""), refusedZero: `""`,
	},
	{
		key:    "units",
		first:  declaration{WithUnits("meters"), PredicateSpec{Units: "meters"}},
		want:   func(m *PredicateMetadata) { m.Units = "meters" },
		stored: `"meters"`,
		change: &declaration{WithUnits("feet"), PredicateSpec{Units: "feet"}}, refused: `"feet"`,
		zero: WithUnits(""), refusedZero: `""`,
	},
	{
		key:    "range",
		first:  declaration{WithRange("0-100"), PredicateSpec{Range: "0-100"}},
		want:   func(m *PredicateMetadata) { m.Range = "0-100" },
		stored: `"0-100"`,
		change: &declaration{WithRange("0-1"), PredicateSpec{Range: "0-1"}}, refused: `"0-1"`,
		zero: WithRange(""), refusedZero: `""`,
	},
	{
		key:    "iri",
		first:  declaration{WithIRI("https://example.org/a"), PredicateSpec{IRI: "https://example.org/a"}},
		want:   func(m *PredicateMetadata) { m.StandardIRI = "https://example.org/a" },
		stored: `"https://example.org/a"`,
		change: &declaration{WithIRI("https://example.org/b"), PredicateSpec{IRI: "https://example.org/b"}}, refused: `"https://example.org/b"`,
		zero: WithIRI(""), refusedZero: `""`,
	},
	{
		key: "alias_type",
		first: declaration{WithAlias(AliasTypeLabel, 1),
			PredicateSpec{IsAlias: true, AliasType: AliasTypeLabel, AliasPriority: 1}},
		want:   func(m *PredicateMetadata) { m.IsAlias, m.AliasType, m.AliasPriority = true, AliasTypeLabel, 1 },
		stored: `"label"`,
		change: &declaration{WithAlias(AliasTypeIdentity, 1),
			PredicateSpec{IsAlias: true, AliasType: AliasTypeIdentity, AliasPriority: 1}}, refused: `"identity"`,
	},
	{
		// Priority 0 is the highest, not an absence.
		key:    "alias_priority",
		first:  declaration{WithAlias(AliasTypeLabel, 0), PredicateSpec{IsAlias: true, AliasType: AliasTypeLabel}},
		want:   func(m *PredicateMetadata) { m.IsAlias, m.AliasType = true, AliasTypeLabel },
		stored: "0",
		change: &declaration{WithAlias(AliasTypeLabel, 5),
			PredicateSpec{IsAlias: true, AliasType: AliasTypeLabel, AliasPriority: 5}}, refused: "5",
	},
	{
		key:    "inverse_of",
		first:  declaration{WithInverseOf("ops.alert.one"), PredicateSpec{InverseOf: "ops.alert.one"}},
		want:   func(m *PredicateMetadata) { m.InverseOf = "ops.alert.one" },
		stored: `"ops.alert.one"`,
		change: &declaration{WithInverseOf("ops.alert.two"), PredicateSpec{InverseOf: "ops.alert.two"}}, refused: `"ops.alert.two"`,
		zero: WithInverseOf(""), refusedZero: `""`,
	},
	{
		key:    "symmetric",
		first:  declaration{WithSymmetric(true), PredicateSpec{Symmetric: true}},
		want:   func(m *PredicateMetadata) { m.IsSymmetric = true },
		stored: "true",
		zero:   WithSymmetric(false), refusedZero: "false",
	},
	{
		key:    "rule_opaque",
		first:  declaration{WithRuleOpaque(true), PredicateSpec{RuleOpaque: true}},
		want:   func(m *PredicateMetadata) { m.RuleOpaque = true },
		stored: "true",
		zero:   WithRuleOpaque(false), refusedZero: "false",
	},
	{
		key:    "weight",
		first:  declaration{WithWeight(1.5), PredicateSpec{Weight: 1.5}},
		want:   func(m *PredicateMetadata) { m.Weight = 1.5 },
		stored: "1.5",
		change: &declaration{WithWeight(-2), PredicateSpec{Weight: -2}}, refused: "-2",
		zero: WithWeight(0), refusedZero: "0",
	},
	{
		key: "projection",
		first: declaration{WithProjection(*amendProjection("https://example.org/a")),
			PredicateSpec{Projection: amendProjection("https://example.org/a")}},
		want:   func(m *PredicateMetadata) { m.Projection = amendProjection("https://example.org/a") },
		stored: "[{PredicateIRI:https://example.org/step NodeClassIRI: ValuePredicateIRI:https://example.org/a}]",
		change: &declaration{WithProjection(*amendProjection("https://example.org/b")),
			PredicateSpec{Projection: amendProjection("https://example.org/b")}},
		refused: "[{PredicateIRI:https://example.org/step NodeClassIRI: ValuePredicateIRI:https://example.org/b}]",
	},
}

// requireRefused checks that a refusal names the predicate, the field and both
// values. The two paths say where the predicate was given differently.
func requireRefused(t *testing.T, err error, path, field, stored, refused string) {
	t.Helper()
	where := fmt.Sprintf("register predicate %q: ", amendPredicate)
	if path == "pack" {
		where = fmt.Sprintf("predicates[0] (%q): ", amendPredicate)
	}
	require.EqualError(t, err, where+"already registered with a different value: "+
		field+" is "+stored+", refused "+refused)
}

func TestLaterRegistrationFillsButNeverChangesAPredicateField(t *testing.T) {
	for _, row := range predicateFields {
		for firstPath, registerFirst := range paths {
			for laterPath, registerLater := range paths {
				t.Run(row.key+"/"+firstPath+" then "+laterPath, func(t *testing.T) {
					defer SnapshotRegistry()()
					ClearRegistry()
					want := amendMetadata(row.want)

					require.NoError(t, registerFirst(nothing), "a bare registration")
					require.NoError(t, registerLater(row.first), "fill")
					assert.Equal(t, want, GetPredicateMetadata(amendPredicate), "after the fill")
					require.NoError(t, registerFirst(row.first), "repeat")
					require.NoError(t, registerLater(nothing), "a registration that gives nothing")
					assert.Equal(t, want, GetPredicateMetadata(amendPredicate), "after the repeats")

					if row.change != nil {
						requireRefused(t, registerLater(*row.change), laterPath, row.key, row.stored, row.refused)
						assert.Equal(t, want, GetPredicateMetadata(amendPredicate), "after the refusal")
					}
				})
			}
		}
		if row.zero == nil {
			continue
		}
		t.Run(row.key+"/zero", func(t *testing.T) {
			defer SnapshotRegistry()()
			ClearRegistry()
			want := amendMetadata(row.want)

			require.NoError(t, registerInCode(amendPredicate, row.zero), "an empty value is not set")
			require.NoError(t, registerInCode(amendPredicate, row.first.code), "so it can be filled")
			requireRefused(t, registerInCode(amendPredicate, row.zero), "code", row.key, row.stored, row.refusedZero)
			assert.Equal(t, want, GetPredicateMetadata(amendPredicate), "after the refusal")
		})
	}
}

// A weight that is not a number does not equal itself in Go, and repeating a
// registration must stay harmless.
func TestRepeatingAWeightThatIsNotANumber(t *testing.T) {
	defer SnapshotRegistry()()
	ClearRegistry()

	require.NoError(t, registerInCode(amendPredicate, WithWeight(math.NaN())))
	require.NoError(t, registerInCode(amendPredicate, WithWeight(math.NaN())))
	require.Error(t, registerInCode(amendPredicate, WithWeight(1)))
}

func TestEntityTypeDescriptionAndClassAreFilledButNeverChanged(t *testing.T) {
	const key = "uxs.uas"
	type details struct{ description, class, superclass string }
	paths := map[string]struct {
		where    string
		register func(details) error
	}{
		"code": {fmt.Sprintf("register entity type %q: ", key), func(d details) error {
			var opts []EntityTypeOption
			if d.description != "" {
				opts = append(opts, WithEntityTypeDescription(d.description))
			}
			if d.class != "" {
				opts = append(opts, WithClassIRI(d.class))
			}
			if d.superclass != "" {
				opts = append(opts, WithSuperclass(d.superclass))
			}
			if refusal := capturePanic(func() { RegisterEntityType(key, opts...) }); refusal != "" {
				return errors.New(refusal)
			}
			return nil
		}},
		"pack": {fmt.Sprintf("entity_types[0] (%q): ", key), func(d details) error {
			spec := EntityTypeSpec{DomainType: key, Description: d.description, ClassIRI: d.class}
			if d.superclass != "" {
				spec.Superclasses = []string{d.superclass}
			}
			return RegisterPack(PackSpec{Name: "amend-test", EntityTypes: []EntityTypeSpec{spec}})
		}},
	}
	for firstPath, first := range paths {
		for laterPath, later := range paths {
			t.Run(firstPath+" then "+laterPath, func(t *testing.T) {
				defer SnapshotRegistry()()
				ClearRegistry()
				all := details{"first", "https://example.org/a", "https://example.org/super"}

				require.NoError(t, first.register(details{}), "a bare registration")
				require.NoError(t, later.register(all), "fill")
				require.NoError(t, first.register(all), "repeat")
				require.NoError(t, later.register(details{superclass: "https://example.org/other"}), "another superclass")
				want := &EntityTypeMetadata{
					DomainType: key, Domain: "uxs", Type: "uas",
					Description: "first", ClassIRI: "https://example.org/a",
					Superclasses: []string{"https://example.org/super", "https://example.org/other"},
				}
				assert.Equal(t, want, GetEntityTypeMetadata(key))

				require.EqualError(t, later.register(details{description: "second", superclass: "https://example.org/lost"}),
					later.where+`already registered with a different value: description is "first", refused "second"`)
				require.EqualError(t, later.register(details{class: "https://example.org/b"}),
					later.where+`already registered with a different value: class_iri is "https://example.org/a", refused "https://example.org/b"`)
				assert.Equal(t, want, GetEntityTypeMetadata(key), "after the refusals")
				assert.Equal(t, []string{key}, LookupEntityTypesByClassIRI("https://example.org/a"))
				assert.Nil(t, LookupEntityTypesByClassIRI("https://example.org/b"))
			})
		}
	}

	t.Run("an empty description over a set one", func(t *testing.T) {
		defer SnapshotRegistry()()
		ClearRegistry()
		RegisterEntityType(key, WithEntityTypeDescription("first"))
		assert.Contains(t, capturePanic(func() { RegisterEntityType(key, WithEntityTypeDescription("")) }),
			`description is "first", refused ""`)
		assert.Equal(t, "first", GetEntityTypeMetadata(key).Description)
	})
}

// The new inverse is already taken, which a check against the other predicates
// reports without the value being changed. The change is what must be named.
func TestRefusalNamesTheChangedInverseBeforeTheTakenOne(t *testing.T) {
	const a, b, c, d = "ops.rel.a", "ops.rel.b", "ops.rel.c", "ops.rel.d"
	for path, register := range map[string]func(name, inverse string) error{
		"code": func(name, inverse string) error { return registerInCode(name, WithInverseOf(inverse)) },
		"pack": func(name, inverse string) error {
			return registerInPack(PredicateSpec{Name: name, InverseOf: inverse})
		},
	} {
		t.Run(path, func(t *testing.T) {
			defer SnapshotRegistry()()
			ClearRegistry()
			require.NoError(t, register(a, b))
			require.NoError(t, register(c, d))

			err := register(a, c)
			require.Error(t, err)
			assert.Contains(t, err.Error(), `"ops.rel.a"`)
			assert.Contains(t, err.Error(), `inverse_of is "ops.rel.b", refused "ops.rel.c"`)
			assert.Equal(t, b, GetInversePredicate(a))
		})
	}

	t.Run("a pack that pairs a new predicate with it", func(t *testing.T) {
		defer SnapshotRegistry()()
		ClearRegistry()
		require.NoError(t, registerInCode(a, WithInverseOf(b)))

		const added = "ops.rel.new"
		err := registerInPack(PredicateSpec{Name: added, InverseOf: a}, PredicateSpec{Name: a, InverseOf: added})
		require.EqualError(t, err, `predicates[1] ("ops.rel.a"): already registered with a different value: `+
			`inverse_of is "ops.rel.b", refused "ops.rel.new"`)
		assert.Equal(t, b, GetInversePredicate(a))
		assert.Nil(t, GetPredicateMetadata(added))
	})
}

func TestNewInverseCannotBreakADeclaredPair(t *testing.T) {
	const a, b, c = "ops.rel.a", "ops.rel.b", "ops.rel.c"
	for path, tt := range map[string]struct {
		where    string
		register func(name, inverse string) error
	}{
		"code": {`register predicate "ops.rel.b": `, func(name, inverse string) error {
			return registerInCode(name, WithInverseOf(inverse))
		}},
		"pack": {`predicates[0] ("ops.rel.b"): `, func(name, inverse string) error {
			return registerInPack(PredicateSpec{Name: name, InverseOf: inverse})
		}},
	} {
		t.Run(path, func(t *testing.T) {
			defer SnapshotRegistry()()
			ClearRegistry()
			require.NoError(t, tt.register(a, b))

			require.EqualError(t, tt.register(b, c),
				tt.where+`cannot declare inverse "ops.rel.c": predicate "ops.rel.a" already declares this one as its inverse`)
			assert.Nil(t, GetPredicateMetadata(b))
			require.NoError(t, tt.register(a, b), "the earlier registration repeats")

			require.NoError(t, tt.register(b, a), "the other half of the pair")
			require.NoError(t, tt.register(a, b), "and repeats after it")
		})
	}
}

func TestPackRefusedAtItsLastEntryChangesNothing(t *testing.T) {
	defer SnapshotRegistry()()
	ClearRegistry()
	Register(amendPredicate, WithDescription("first"))
	RegisterEntityType("uxs.uas", WithClassIRI("https://example.org/a"))

	for name, pack := range map[string]PackSpec{
		"predicate": {Predicates: []PredicateSpec{{Name: "ops.alert.new"}, {Name: amendPredicate, Description: "second"}}},
		"entity type": {
			Predicates:  []PredicateSpec{{Name: "ops.alert.new"}},
			EntityTypes: []EntityTypeSpec{{DomainType: "uxs.ugv"}, {DomainType: "uxs.uas", ClassIRI: "https://example.org/b"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			pack.Name = "amend-test"
			pack.Prefixes = []PrefixSpec{{Prefix: "amend", Namespace: "https://example.org/amend/"}}
			prefixesRegistered := false
			err := RegisterPack(pack, WithPrefixRegistrar(func([]PrefixSpec) error {
				prefixesRegistered = true
				return nil
			}))
			require.ErrorContains(t, err, "already registered with a different value")
			assert.False(t, prefixesRegistered, "the prefix registrar must not run")
			assert.Equal(t, []string{amendPredicate}, ListRegisteredPredicates())
			assert.Equal(t, "first", GetPredicateMetadata(amendPredicate).Description)
			assert.Equal(t, []string{"uxs.uas"}, ListRegisteredEntityTypes())
			assert.Equal(t, "https://example.org/a", GetEntityTypeMetadata("uxs.uas").ClassIRI)
		})
	}
}

// A pack can hold two faults: an inverse another predicate has taken, and a
// changed entity type. The change is what must be named.
func TestPackNamesAChangedEntityTypeBeforeATakenInverse(t *testing.T) {
	const oldClass, newClass = "https://example.org/old", "https://example.org/new"
	takenInverse := PredicateSpec{Name: "ops.rel.b", InverseOf: "ops.rel.c"}
	for name, tt := range map[string]struct {
		change EntityTypeSpec
		want   string
	}{
		"description": {EntityTypeSpec{DomainType: "uxs.uas", Description: "second"}, `description is "first", refused "second"`},
		"class IRI": {
			EntityTypeSpec{DomainType: "uxs.uas", ClassIRI: newClass},
			fmt.Sprintf("class_iri is %q, refused %q", oldClass, newClass),
		},
	} {
		t.Run(name, func(t *testing.T) {
			defer SnapshotRegistry()()
			ClearRegistry()
			Register("ops.rel.a", WithInverseOf("ops.rel.b"))
			RegisterEntityType("uxs.uas", WithEntityTypeDescription("first"), WithClassIRI(oldClass))
			require.ErrorContains(t, registerInPack(takenInverse), "already declares this one as its inverse",
				"the inverse alone is refused, so this pack has two faults")
			wantType := GetEntityTypeMetadata("uxs.uas")

			prefixesRegistered := false
			err := RegisterPack(PackSpec{
				Name:        "amend-test",
				Prefixes:    []PrefixSpec{{Prefix: "amend", Namespace: "https://example.org/amend/"}},
				Predicates:  []PredicateSpec{takenInverse},
				EntityTypes: []EntityTypeSpec{tt.change},
			}, WithPrefixRegistrar(func([]PrefixSpec) error {
				prefixesRegistered = true
				return nil
			}))
			require.EqualError(t, err, `entity_types[0] ("uxs.uas"): already registered with a different value: `+tt.want)
			assert.False(t, prefixesRegistered, "the prefix registrar must not run")
			assert.Equal(t, []string{"ops.rel.a"}, ListRegisteredPredicates())
			assert.Equal(t, []string{"uxs.uas"}, ListRegisteredEntityTypes())
			assert.Equal(t, wantType, GetEntityTypeMetadata("uxs.uas"))
		})
	}
}

// A symmetric predicate is its own inverse, so it cannot also be another's.
func TestSymmetricPredicateCannotBeAnothersInverse(t *testing.T) {
	const a, b = "ops.rel.a", "ops.rel.b"
	naming := declaration{WithInverseOf(b), PredicateSpec{InverseOf: b}}
	symmetric := declaration{WithSymmetric(true), PredicateSpec{Symmetric: true}}
	for path, tt := range map[string]struct {
		where    string
		register func(name string, d declaration) error
	}{
		"code": {"register predicate %q: ", func(name string, d declaration) error { return registerInCode(name, d.code) }},
		"pack": {"predicates[0] (%q): ", func(name string, d declaration) error {
			d.pack.Name = name
			return registerInPack(d.pack)
		}},
	} {
		t.Run(path+"/named as an inverse, then symmetric", func(t *testing.T) {
			defer SnapshotRegistry()()
			ClearRegistry()
			require.NoError(t, tt.register(a, naming))
			require.NoError(t, tt.register(b, nothing))

			require.EqualError(t, tt.register(b, symmetric), fmt.Sprintf(tt.where, b)+
				`cannot be symmetric: predicate "ops.rel.a" already declares this one as its inverse`)
			assert.Equal(t, b, GetInversePredicate(a))
			assert.Empty(t, GetInversePredicate(b))
			require.NoError(t, tt.register(a, naming), "the earlier registration repeats")
		})
		t.Run(path+"/symmetric, then named as an inverse", func(t *testing.T) {
			defer SnapshotRegistry()()
			ClearRegistry()
			require.NoError(t, tt.register(b, symmetric))

			require.EqualError(t, tt.register(a, naming), fmt.Sprintf(tt.where, a)+
				`inverse predicate "ops.rel.b" is symmetric, so it is its own inverse, not that of "ops.rel.a"`)
			assert.Nil(t, GetPredicateMetadata(a))
			require.NoError(t, tt.register(b, symmetric), "the earlier registration repeats")
		})
		t.Run(path+"/unrelated", func(t *testing.T) {
			defer SnapshotRegistry()()
			ClearRegistry()
			require.NoError(t, tt.register(a, naming))
			require.NoError(t, tt.register("ops.rel.peer", symmetric))
			assert.Equal(t, "ops.rel.peer", GetInversePredicate("ops.rel.peer"))
		})
	}

	entries := []PredicateSpec{{Name: a, InverseOf: b}, {Name: b, Symmetric: true}}
	for name, specs := range map[string][]PredicateSpec{
		"one pack":                  entries,
		"one pack, the other order": {entries[1], entries[0]},
	} {
		t.Run(name, func(t *testing.T) {
			defer SnapshotRegistry()()
			ClearRegistry()
			require.ErrorContains(t, registerInPack(specs...), "symmetric")
			assert.Empty(t, ListRegisteredPredicates())
		})
	}
}

// historyEntry is one predicate in a generated registration.
type historyEntry struct {
	name, description, iri, inverse string
	symmetric                       bool
	weight                          float64
	// clears names a detail given as its empty value, which only code can do.
	clears string
}

// historyState is the model: what each predicate holds after the registrations
// that were accepted.
type historyState map[string]historyEntry

// after returns the state once entries are registered together, or false when
// the requirement refuses them: a set detail would change, or two predicates
// would disagree about being each other's inverse.
func (s historyState) after(entries []historyEntry) (historyState, bool) {
	next := historyState{}
	for name, held := range s {
		next[name] = held
	}
	fill := func(held *string, given string) bool {
		if *held == "" {
			*held = given
		}
		return given == "" || *held == given
	}
	for _, e := range entries {
		held := next[e.name]
		held.name = e.name
		if e.clears == "description" && held.description != "" || e.clears == "inverse" && held.inverse != "" {
			return s, false
		}
		ok := fill(&held.description, e.description) && fill(&held.iri, e.iri) && fill(&held.inverse, e.inverse)
		held.symmetric = held.symmetric || e.symmetric
		if held.weight == 0 {
			held.weight = e.weight
		}
		if !ok || e.weight != 0 && held.weight != e.weight {
			return s, false
		}
		next[e.name] = held
	}
	for name, held := range next {
		if held.symmetric && held.inverse != "" {
			return s, false
		}
		if other, ok := next[held.inverse]; ok && (other.symmetric || other.inverse != "" && other.inverse != name) {
			return s, false
		}
	}
	return next, true
}

func (e historyEntry) inCode() error {
	var opts []Option
	if e.description != "" || e.clears == "description" {
		opts = append(opts, WithDescription(e.description))
	}
	if e.iri != "" {
		opts = append(opts, WithIRI(e.iri))
	}
	if e.inverse != "" || e.clears == "inverse" {
		opts = append(opts, WithInverseOf(e.inverse))
	}
	if e.symmetric {
		opts = append(opts, WithSymmetric(true))
	}
	if e.weight != 0 {
		opts = append(opts, WithWeight(e.weight))
	}
	return registerInCode(e.name, opts...)
}

func historyInPack(entries []historyEntry) error {
	specs := make([]PredicateSpec, 0, len(entries))
	for _, e := range entries {
		specs = append(specs, PredicateSpec{
			Name: e.name, Description: e.description, IRI: e.iri, InverseOf: e.inverse, Symmetric: e.symmetric, Weight: e.weight,
		})
	}
	return registerInPack(specs...)
}

// TestPropRegistrationHistory registers random sequences and compares the
// registry with the model after each one. Every accepted registration is then
// repeated: no later one may have made that fail. The named cases are in the
// tests above.
func TestPropRegistrationHistory(t *testing.T) {
	defer SnapshotRegistry()()
	names := []string{"ops.rel.a", "ops.rel.b", "ops.rel.c", "ops.rel.d"}
	iris := []string{"", "https://example.org/a", "https://example.org/b"}

	rapid.Check(t, func(t *rapid.T) {
		ClearRegistry()
		state := historyState{}
		var accepted []func() error

		for step := range rapid.IntRange(1, 12).Draw(t, "steps") {
			inCode := rapid.Bool().Draw(t, "in_code")
			count := 1
			if !inCode {
				count = rapid.IntRange(1, 3).Draw(t, "entries")
			}
			var entries []historyEntry
			for _, name := range rapid.Permutation(names).Draw(t, "names")[:count] {
				e := historyEntry{
					name:        name,
					description: rapid.SampledFrom([]string{"", "", "one", "two"}).Draw(t, "description"),
					iri:         rapid.SampledFrom(iris).Draw(t, "iri"),
					inverse:     rapid.SampledFrom(append([]string{"", "", "", ""}, names...)).Draw(t, "inverse"),
					symmetric:   rapid.SampledFrom([]bool{false, false, false, true}).Draw(t, "symmetric"),
					weight:      rapid.SampledFrom([]float64{0, 0, 1, -1}).Draw(t, "weight"),
				}
				if inCode {
					switch clears := rapid.SampledFrom([]string{"", "", "", "description", "inverse"}).Draw(t, "clears"); clears {
					case "description":
						e.clears, e.description = clears, ""
					case "inverse":
						e.clears, e.inverse = clears, ""
					}
				}
				entries = append(entries, e)
			}
			register := func() error { return historyInPack(entries) }
			if inCode {
				register = entries[0].inCode
			}

			next, ok := state.after(entries)
			err := register()
			if ok {
				require.NoError(t, err, "step %d: %+v after %+v", step, entries, state)
				if entries[0].clears == "" {
					accepted = append(accepted, register)
				}
			} else {
				require.Error(t, err, "step %d: %+v after %+v", step, entries, state)
			}
			state = next
			requireHistory(t, state, iris)
		}
		for i, repeat := range accepted {
			require.NoError(t, repeat(), "repeat of accepted registration %d", i)
		}
		requireHistory(t, state, iris)
	})
}

func requireHistory(t *rapid.T, state historyState, iris []string) {
	require.Len(t, ListRegisteredPredicates(), len(state))
	byIRI := map[string][]string{}
	for name, want := range state {
		got := GetPredicateMetadata(name)
		require.NotNil(t, got, name)
		require.Equal(t, want, historyEntry{
			name: got.Name, description: got.Description, iri: got.StandardIRI, inverse: got.InverseOf,
			symmetric: got.IsSymmetric, weight: got.Weight,
		})
		byIRI[want.iri] = append(byIRI[want.iri], name)
	}
	for _, iri := range iris[1:] {
		slices.Sort(byIRI[iri])
		require.Equal(t, byIRI[iri], LookupByIRI(iri), iri)
	}
}
