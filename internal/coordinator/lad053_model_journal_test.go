package coordinator

import (
	"context"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/providers"
)

type lad053Model struct {
	identity providers.ModelIdentity
	price    providers.TokenPrice
}

func (model lad053Model) Identity() providers.ModelIdentity { return model.identity }
func (lad053Model) ObserveThink(context.Context, agentloop.ModelInput) (agentloop.ModelTurn, error) {
	return agentloop.ModelTurn{}, nil
}
func (model lad053Model) Price() providers.TokenPrice { return model.price }

func TestLAD053EachSelectedModelGetsItsOwnRegistrationAndJournalIdentity(t *testing.T) {
	repositories := openGraphProjectionRepositories(t)
	identity := func(name string) providers.ModelIdentity {
		return providers.ModelIdentity{
			Provider: providers.ProviderIdentity{
				Adapter: "responses", AdapterVersion: "v1",
				Provider: "OpenAI", ProviderVersion: "v1",
			},
			Model: name, Revision: name,
		}
	}
	amount, err := providers.NewExactAmount("USD", 1, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	luna := lad053Model{identity: identity("luna"), price: providers.TokenPrice{Input: amount}}
	terra := lad053Model{identity: identity("terra"), price: providers.TokenPrice{Input: amount}}
	execution := &AgentExecution{repositories: repositories}
	lunaRegistration, err := execution.registerProvider(context.Background(), luna)
	if err != nil {
		t.Fatal(err)
	}
	terraRegistration, err := execution.registerProvider(context.Background(), terra)
	if err != nil {
		t.Fatal(err)
	}
	if lunaRegistration.PricingRevisionID == terraRegistration.PricingRevisionID {
		t.Fatal("two selected models share one pricing attribution")
	}
	lunaJournal := newAgentToolJournal(repositories, nil, domain.TaskID{}, domain.RunID{}, lunaRegistration, luna.Identity())
	terraJournal := newAgentToolJournal(repositories, nil, domain.TaskID{}, domain.RunID{}, terraRegistration, terra.Identity())
	if lunaJournal.model.Model != "luna" || terraJournal.model.Model != "terra" {
		t.Fatalf("journal identities = %q, %q", lunaJournal.model.Model, terraJournal.model.Model)
	}
}
