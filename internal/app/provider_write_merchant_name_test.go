package app_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wesm/moneyflow/internal/app"
	"github.com/wesm/moneyflow/internal/domain"
	"github.com/wesm/moneyflow/internal/provider"
	"github.com/wesm/moneyflow/internal/store"
)

// sameNameProfile is a provider profile with one transaction for each of three merchants. Monarch
// tells the first two apart only by ID; their names differ only in capitalization.
type sameNameProfile struct {
	service *app.Service
	handle  store.Profile
	source  *fakeProviderSource
	// byMerchant holds the merchant and transaction for each provider merchant ID.
	byMerchant map[string]domain.TransactionRecord
}

func sameNameSnapshot(t *testing.T, withTwin bool) domain.ImportSnapshot {
	t.Helper()
	snapshot := providerSnapshot(t, providerWriteTime(), 3)
	snapshot.Merchants = append(snapshot.Merchants, domain.ImportEntity{
		Kind: domain.EntityKindMerchant, ExternalID: "merchant-other", Label: "Other Merchant",
	})
	snapshot.Transactions[2].MerchantExternalID = "merchant-other"
	if withTwin {
		snapshot.Merchants = append(snapshot.Merchants, domain.ImportEntity{
			Kind: domain.EntityKindMerchant, ExternalID: "merchant-twin", Label: "EXAMPLE MERCHANT",
		})
		snapshot.Transactions[1].MerchantExternalID = "merchant-twin"
	}
	return snapshot
}

func newSameNameProfile(t *testing.T, kind string, withTwin bool) sameNameProfile {
	t.Helper()
	service, handle := newProviderRefreshService(t)
	identity := provider.ProfileIdentity{Kind: kind, RemoteID: "profile-example"}
	source := &fakeProviderSource{
		identity: identity, snapshot: sameNameSnapshot(t, withTwin), fingerprint: "session-a",
	}
	require.NoError(t, service.ConfigureProvider(app.ProviderRuntime{
		ReadSource: source,
		WriteSource: &writeProviderSource{
			fakeProviderSource: source, writer: &scriptedProviderWriter{identity: identity},
		},
		Provider: kind, Currency: "USD", Scale: 2,
		Renderer: "tui", InstanceID: "same-name", Now: providerWriteTime,
	}))
	profile := sameNameProfile{service: service, handle: handle, source: source}
	profile.refresh(t)
	return profile
}

func (profile *sameNameProfile) refresh(t *testing.T) {
	t.Helper()
	_, err := profile.service.RefreshProvider(t.Context(), app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profile.handle.Load(t.Context())
	require.NoError(t, err)
	external := make(map[domain.EntityID]string)
	for _, identity := range loaded.Committed.ExternalIdentities {
		if identity.EntityType == domain.EntityKindMerchant {
			external[identity.EntityID] = identity.ExternalID
		}
	}
	profile.byMerchant = make(map[string]domain.TransactionRecord)
	for _, transaction := range loaded.Committed.Transactions {
		profile.byMerchant[external[transaction.MerchantID]] = transaction
	}
}

// edit builds a merchant edit of the transaction that a provider merchant has. Whole-merchant
// scope edits the merchant itself. An empty destination renames it to label.
func (profile *sameNameProfile) edit(
	scope app.EditScope, source string, destination string, label string,
) app.MutationRequest {
	return app.MutationRequest{
		Action: app.ActionEditMerchant, ExpectedRevision: profile.service.Revision(),
		State: detailViewState(), Selection: app.EmptySelection(),
		Target: &app.RowTarget{
			Kind: app.IdentityTransaction, Identity: string(profile.byMerchant[source].ID),
		},
		Input: app.EditInput{
			Scope: scope, DestinationID: profile.byMerchant[destination].MerchantID, Label: label,
		},
	}
}

func (profile *sameNameProfile) commit(t *testing.T) error {
	t.Helper()
	_, err := profile.service.Commit(t.Context(), app.CommitRequest{
		ExpectedRevision: profile.service.Revision(), ReviewedRevision: profile.service.Revision(),
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	return err
}

func assertAmbiguousMerchant(t *testing.T, err error, name string) {
	t.Helper()
	var failure *app.AppError
	require.ErrorAs(t, err, &failure)
	assert.Equal(t, app.AppProviderWriteUnsupported, failure.Code)
	assert.Equal(t, name, failure.AmbiguousMerchantName)
	assert.Contains(t, failure.Detail, name)
}

func TestMonarchEditIntoASharedMerchantNameIsRejectedBeforeStaging(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name                string
		scope               app.EditScope
		source, destination string
		label, wantName     string
	}{
		{"merge the same-name merchant", app.EditScopeEntity, "merchant-twin", "merchant-example", "Example Merchant", "Example Merchant"},
		{"merge another merchant", app.EditScopeEntity, "merchant-other", "merchant-example", "Example Merchant", "Example Merchant"},
		{"reassign a transaction", app.EditScopeTransactions, "merchant-other", "merchant-twin", "", "EXAMPLE MERCHANT"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			profile := newSameNameProfile(t, "monarch", true)
			before := profile.service.Revision()
			request := profile.edit(test.scope, test.source, test.destination, test.label)

			_, err := profile.service.PreviewMutation(t.Context(), request)
			assertAmbiguousMerchant(t, err, test.wantName)
			_, err = profile.service.Mutate(t.Context(), request)
			assertAmbiguousMerchant(t, err, test.wantName)

			loaded, err := profile.handle.Load(t.Context())
			require.NoError(t, err)
			assert.Empty(t, loaded.Journal)
			assert.Equal(t, before, loaded.Revision)
		})
	}
}

func TestMerchantEditsThatAvoidASharedNameStageAndCommit(t *testing.T) {
	t.Parallel()
	type edit struct {
		scope                      app.EditScope
		source, destination, label string
	}
	for _, test := range []struct {
		name, kind string
		edits      []edit
	}{
		{"merge into a merchant with a unique name", "monarch", []edit{
			{app.EditScopeEntity, "merchant-twin", "merchant-other", "Other Merchant"},
		}},
		{"merge after giving the destination a unique name", "monarch", []edit{
			{app.EditScopeEntity, "merchant-example", "", "Renamed Merchant"},
			{app.EditScopeEntity, "merchant-twin", "merchant-example", "Renamed Merchant"},
		}},
		{"move a transaction away and back", "monarch", []edit{
			{app.EditScopeTransactions, "merchant-example", "merchant-other", ""},
			{app.EditScopeTransactions, "merchant-example", "merchant-example", ""},
		}},
		{"merge same-name YNAB payees, which are written by ID", "ynab", []edit{
			{app.EditScopeEntity, "merchant-twin", "merchant-example", "Example Merchant"},
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			profile := newSameNameProfile(t, test.kind, true)
			for _, edit := range test.edits {
				_, err := profile.service.Mutate(t.Context(),
					profile.edit(edit.scope, edit.source, edit.destination, edit.label))
				require.NoError(t, err)
			}

			assert.NoError(t, profile.commit(t))
		})
	}
}

func TestMonarchCommitNamesAMerchantThatBecameAmbiguousAfterStaging(t *testing.T) {
	t.Parallel()
	profile := newSameNameProfile(t, "monarch", false)
	_, err := profile.service.Mutate(t.Context(), profile.edit(
		app.EditScopeEntity, "merchant-other", "merchant-example", "Example Merchant"))
	require.NoError(t, err)
	twin := sameNameSnapshot(t, true)
	twin.ObservedAt = twin.ObservedAt.Add(time.Minute)
	profile.source.setSnapshot(twin)
	profile.refresh(t)

	err = profile.commit(t)

	assertAmbiguousMerchant(t, err, "Example Merchant")
	loaded, err := profile.handle.Load(t.Context())
	require.NoError(t, err)
	assert.Len(t, loaded.Journal, 1, "the edit stays pending")
	state, err := profile.handle.ProviderState(t.Context())
	require.NoError(t, err)
	assert.Nil(t, state.Write)
}
