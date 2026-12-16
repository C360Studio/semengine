//go:build integration

package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/config"
	graphlexical "github.com/c360studio/semengine/processor/graph-lexical"
)

// TestLexicalBootsBesideTypedRequests: the search input graph-lexical adds to its declaration does
// not refuse a composition of one instance over another component's interface type. A product's own
// verb beside the search, with its client, and a client of the search whose port has the product's
// own type each boot.
func TestLexicalBootsBesideTypedRequests(t *testing.T) {
	for name, tc := range map[string]struct {
		subject, interfaceType string
		served                 bool // a product component answers subject
	}{
		"a verb of the product's own":        {"graph.lexical.query.sources", "app.sources", true},
		"a client of the search, own typing": {"graph.lexical.query.search", "app.search", false},
	} {
		t.Run(name, func(t *testing.T) {
			registry := component.NewRegistry()
			require.NoError(t, graphlexical.Register(registry))
			ports := []component.PortDefinition{{Name: "request", Required: true, Config: component.NATSRequestPort{
				Subject:   tc.subject,
				Interface: &component.InterfaceContract{Type: tc.interfaceType, Version: "v1"},
			}}}
			components := config.ComponentConfigs{
				"lexical": bootFindingsProcessor("graph-lexical"),
				"client":  bootFindingsProcessor("client"),
			}
			registerBootFindingsFactory(t, registry, "client", component.PortConfig{Outputs: ports})
			if tc.served {
				registerBootFindingsFactory(t, registry, "server", component.PortConfig{Inputs: ports})
				components["server"] = bootFindingsProcessor("server")
			}
			_, err := newBootFindingsManager(t, fixtureClient(t), registry, "lexical-beside-"+tc.interfaceType[len("app."):],
				components, nil)
			require.NoError(t, err)
		})
	}
}
