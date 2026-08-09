package storage

import (
	"context"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

func TestLAD052ProviderPriceRestartAndRevisionHistory(t *testing.T) {
	repositories := openTestRepositories(t)
	usd, err := domain.ParseCurrencyCode("USD")
	if err != nil {
		t.Fatal(err)
	}
	input := EnsureProviderRegistration{
		DisplayName: "OpenAI", ProviderType: "openai",
		AdapterName: "responses", AdapterVersion: "v1",
		ProviderVersion: "v1", EndpointRedacted: "api.openai.com/responses",
		CapabilitiesJSON: `{"tools":true}`,
		ModelIdentifier:  "model", ModelVersion: "revision",
		Currency: usd,
		Prices: []ProviderPriceComponent{{
			UsageKind: "input", MinorNumerator: 1, TokenDenominator: 1_000_000,
		}},
	}
	first, err := repositories.EnsureProviderRegistration(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := repositories.EnsureProviderRegistration(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if restarted != first {
		t.Fatalf("same declaration registered as %+v, want %+v", restarted, first)
	}

	input.Prices[0].MinorNumerator = 2
	changed, err := repositories.EnsureProviderRegistration(context.Background(), input)
	if err != nil {
		t.Fatalf("changed published price was refused: %v", err)
	}
	if changed.PricingRevisionID == first.PricingRevisionID {
		t.Fatal("changed published price reused the old immutable revision")
	}
	var revisions, effectiveTimes int
	if err := repositories.database.sql.QueryRowContext(
		context.Background(),
		`SELECT count(*), count(DISTINCT effective_at_unix_micros)
		 FROM provider_pricing_revisions
		 WHERE provider_id = ? AND model_identifier = ? AND model_version = ?`,
		first.ProviderID, input.ModelIdentifier, input.ModelVersion,
	).Scan(&revisions, &effectiveTimes); err != nil {
		t.Fatal(err)
	}
	if revisions != 2 || effectiveTimes != 2 {
		t.Fatalf("price history has %d revision(s), %d effective time(s)",
			revisions, effectiveTimes)
	}
}
