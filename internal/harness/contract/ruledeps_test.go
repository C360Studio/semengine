package contract

import "testing"

// ruleDepsRule is the requirement every violation names.
const ruleDepsRule = "(rule-actions › The rule package reaches no agentic or governance package)"

// rulePackages is the pattern both tests list: the rule package and every package under it.
const rulePackages = "./processor/rule/..."

// TestRuleReachesNoAgenticOrGovernancePackage holds the rule that the rule engine brings in neither
// the agentic domain nor governance: a product's action type is a handler it hands the engine, never
// a package the engine imports.
//
// Requirement: rule-actions/The rule package reaches no agentic or governance package
func TestRuleReachesNoAgenticOrGovernancePackage(t *testing.T) {
	root := repoRoot(t)
	requireNoViolations(t, "rule dependency", ruleDeps(listDeps(t, root, rulePackages)))
}

// Requirement: rule-actions/The rule package reaches no agentic or governance package
func TestRuleReachesNoAgenticOrGovernancePackageSensitivity(t *testing.T) {
	base := map[string]string{
		"go.mod":                       "module example.com/fixture\n\ngo 1.26\n",
		"agentic/a.go":                 "package agentic\n",
		"vocabulary/agentic/v.go":      "package agentic\n",
		"processor/agentic-tools/t.go": "package agentictools\n",
		"governance/g.go":              "package governance\n",
		"agenticx/x.go":                "package agenticx\n",
		"notagentic/n.go":              "package notagentic\n",
		"notgovernance/n.go":           "package notgovernance\n",
		"middle/m.go":                  "package middle\n",
		"processor/rule/rule.go": "package rule\n\nimport (\n\t_ \"example.com/fixture/agenticx\"\n" +
			"\t_ \"example.com/fixture/notagentic\"\n\t_ \"example.com/fixture/notgovernance\"\n)\n",
		"processor/rule/comment.go":   "// Package rule names agentic and governance in a comment only.\npackage rule\n",
		"processor/rule/rule_test.go": "package rule\n\nimport _ \"example.com/fixture/governance\"\n",
		// The forbidden edge runs through a package under the rule package, so a check of the rule
		// package alone, without its subpackages, misses it.
		"processor/rule/expression/e.go": "package expression\n\nimport _ \"example.com/fixture/middle\"\n",
	}
	tree := func(middle string) map[string]string {
		files := make(map[string]string, len(base))
		for name, content := range base {
			files[name] = content
		}
		if middle != "" {
			files["middle/m.go"] = "package middle\n\nimport _ \"example.com/fixture/" + middle + "\"\n"
		}
		return files
	}

	// The clean fixture reaches neighbours whose names contain agentic or governance without such an
	// element; a test file's import is not a dependency of the package.
	root, _ := writeTree(t, tree(""))
	requireNoViolations(t, "clean fixture", ruleDeps(listDeps(t, root, rulePackages)))

	// Each forbidden path is reached through a package a rule package imports.
	for _, forbidden := range []string{"agentic", "vocabulary/agentic", "processor/agentic-tools", "governance"} {
		t.Run(forbidden, func(t *testing.T) {
			root, _ := writeTree(t, tree(forbidden))
			requireViolation(t, ruleDeps(listDeps(t, root, rulePackages)),
				"processor/rule reaches example.com/fixture/"+forbidden+" ", ruleDepsRule)
		})
	}

	// A forbidden element outside the module, read from planted go list output: the fixture module
	// cannot fetch one.
	requireViolation(t, ruleDeps([]string{"example.com/fixture/processor/rule", "example.org/policy/governance/v2"}),
		"example.org/policy/governance/v2", ruleDepsRule)
	requireViolation(t, ruleDeps(nil), "listed no package", ruleDepsRule)
}

// ruleDeps reads go list -deps output and names each path with an agentic or governance element.
func ruleDeps(deps []string) []string {
	return forbiddenDeps(deps, "processor/rule", ruleDepsRule, func(element string) bool {
		return isAgenticElement(element) || element == "governance"
	})
}
