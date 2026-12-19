package app_test

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wesm/moneyflow/internal/app"
	"github.com/wesm/moneyflow/internal/domain"
)

func TestToolTransactionWindowUsesLiteralSearchAndExactPartitions(t *testing.T) {
	t.Parallel()

	first := toolTransaction(t, "transaction_a", "2026-08-01", "Example [Market]", "Food", "private.memo", -1250, "USD", 2)
	second := toolTransaction(t, "transaction_b", "2026-08-02", "Other Merchant", "Travel", "literal dot .", -900, "EUR", 2)
	third := toolTransaction(t, "transaction_c", "2026-08-03", "EXAMPLE [MARKET]", "Travel", "", -500, "USD", 2)
	service, err := app.NewService([]domain.Transaction{first, second, third})
	require.NoError(t, err)

	byNotes, err := service.TransactionWindow(context.Background(), app.TransactionWindowRequest{
		Filter: app.TransactionFilter{LiteralQuery: "PRIVATE.MEMO"}, Limit: 20,
	})
	require.NoError(t, err)
	require.Len(t, byNotes.Rows, 1)
	assert.Equal(t, "transaction_a", byNotes.Rows[0].ID)

	byLiteralMerchant, err := service.TransactionWindow(context.Background(), app.TransactionWindowRequest{
		Filter: app.TransactionFilter{MerchantSubstring: "[market]"}, Limit: 20,
	})
	require.NoError(t, err)
	assert.Equal(t, 2, byLiteralMerchant.Total)
	assert.Equal(t, []string{"transaction_c", "transaction_a"}, transactionIDsFromWindow(byLiteralMerchant))

	minimum := domain.Money{Minor: -1000, Currency: "USD", Scale: 2}
	bounded, err := service.TransactionWindow(context.Background(), app.TransactionWindowRequest{
		Filter: app.TransactionFilter{MinAmount: &minimum}, Limit: 20,
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"transaction_c"}, transactionIDsFromWindow(bounded))

	reversedStart, err := domain.ParseDate("2026-08-03")
	require.NoError(t, err)
	reversedEnd, err := domain.ParseDate("2026-08-01")
	require.NoError(t, err)
	_, err = service.TransactionWindow(context.Background(), app.TransactionWindowRequest{
		Filter: app.TransactionFilter{StartDate: &reversedStart, EndDate: &reversedEnd}, Limit: 20,
	})
	assert.Error(t, err)
	_, err = service.TransactionWindow(context.Background(), app.TransactionWindowRequest{Limit: 1001})
	assert.Error(t, err)
}

func TestToolCatalogAndAccountProjectionAreBoundedAndDetached(t *testing.T) {
	t.Parallel()

	profile := newMemoryProfile(t, 5)
	profile.snapshot.Committed.Transactions[1].Amount = domain.Money{Minor: -200, Currency: "EUR", Scale: 2}
	service, err := app.NewProfileService(context.Background(), profile)
	require.NoError(t, err)

	catalog, err := service.CatalogProjection(context.Background(), app.CatalogWindowRequest{
		ExpectedRevision: 5,
		Groups:           app.CollectionWindowRequest{Offset: 0, Limit: 1},
		Categories:       app.CollectionWindowRequest{Offset: 1, Limit: 1},
		Merchants:        app.CollectionWindowRequest{Offset: 0, Limit: 1},
	})
	require.NoError(t, err)
	assert.Equal(t, 3, catalog.GroupTotal)
	assert.Len(t, catalog.Groups, 1)
	assert.Equal(t, 4, catalog.CategoryTotal)
	assert.Len(t, catalog.Categories, 1)
	assert.Equal(t, 2, catalog.MerchantTotal)
	assert.Len(t, catalog.Merchants, 1)

	account, err := service.AccountProjection(context.Background(), app.AccountProjectionRequest{
		ExpectedRevision: 5, Partitions: app.CollectionWindowRequest{Offset: 1, Limit: 1},
	})
	require.NoError(t, err)
	assert.Equal(t, uint64(5), account.Revision)
	assert.Equal(t, 2, account.TransactionCount)
	assert.Equal(t, 2, account.PartitionTotal)
	assert.Equal(t, 1, account.PartitionOffset)
	assert.Equal(t, []app.MoneyPartition{
		{Currency: "USD", Scale: 2, TransactionCount: 1},
	}, account.MoneyPartitions)

	profile.advanceExternally(hideOperation(1, "transaction_a"))
	advanced, err := service.AccountProjection(context.Background(), app.AccountProjectionRequest{
		Partitions: app.CollectionWindowRequest{Limit: 1},
	})
	require.NoError(t, err)
	assert.Equal(t, uint64(6), advanced.Revision)
}

func TestToolCatalogRejectsMerchantTotalOverflow(t *testing.T) {
	t.Parallel()

	first := toolTransaction(t, "transaction_a", "2026-08-01", "Merchant", "Food", "", math.MaxInt64, "USD", 2)
	second := toolTransaction(t, "transaction_b", "2026-08-01", "Merchant", "Food", "", 1, "USD", 2)
	second.Merchant.ID = first.Merchant.ID
	service, err := app.NewService([]domain.Transaction{first, second})
	require.NoError(t, err)

	_, err = service.CatalogProjection(context.Background(), app.CatalogWindowRequest{
		Groups: app.CollectionWindowRequest{Limit: 1}, Categories: app.CollectionWindowRequest{Limit: 1},
		Merchants: app.CollectionWindowRequest{Limit: 1},
	})
	require.Error(t, err)
	var appErr *app.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, app.AppStoreCorrupt, appErr.Code)
}

func TestToolSpendingSummaryScansBeyondReturnWindow(t *testing.T) {
	t.Parallel()

	transactions := make([]domain.Transaction, 1_001)
	for index := range transactions {
		transactions[index] = toolTransaction(t, "transaction_"+string(rune(index+1)), "2026-08-01", "Merchant", "Food", "", -1, "USD", 2)
		transactions[index].Category.ID = "category_food"
	}
	service, err := app.NewService(transactions)
	require.NoError(t, err)
	start, err := domain.ParseDate("2026-08-01")
	require.NoError(t, err)

	summary, err := service.SpendingSummary(context.Background(), app.SpendingSummaryRequest{
		StartDate: &start, EndDate: &start, GroupBy: domain.DimensionCategory, Limit: 10,
	})
	require.NoError(t, err)
	require.Len(t, summary.Groups, 1)
	assert.Equal(t, 1_001, summary.Groups[0].TransactionCount)
	assert.Equal(t, int64(-1_001), summary.Groups[0].Total.Minor)
}

func TestToolCatalogFiltersMerchantsByQueryAndID(t *testing.T) {
	t.Parallel()

	first := toolTransaction(t, "transaction_a", "2026-08-01", "Alpha Roasters", "Food", "", -500, "USD", 2)
	second := toolTransaction(t, "transaction_b", "2026-08-02", "Beta Coffee", "Food", "", -700, "USD", 2)
	third := toolTransaction(t, "transaction_c", "2026-08-03", "Gamma Roasters", "Food", "", -900, "USD", 2)
	service, err := app.NewService([]domain.Transaction{first, second, third})
	require.NoError(t, err)

	byQuery, err := service.CatalogProjection(t.Context(), app.CatalogWindowRequest{
		Groups: app.CollectionWindowRequest{Limit: 1}, Categories: app.CollectionWindowRequest{Limit: 1},
		Merchants:     app.CollectionWindowRequest{Limit: 10},
		MerchantQuery: "roast",
	})
	require.NoError(t, err)
	assert.Equal(t, 2, byQuery.MerchantTotal)
	require.Len(t, byQuery.Merchants, 2)
	assert.Equal(t, "Alpha Roasters", byQuery.Merchants[0].Merchant.Label)
	assert.Equal(t, "Gamma Roasters", byQuery.Merchants[1].Merchant.Label)

	byID, err := service.CatalogProjection(t.Context(), app.CatalogWindowRequest{
		Groups: app.CollectionWindowRequest{Limit: 1}, Categories: app.CollectionWindowRequest{Limit: 1},
		Merchants:  app.CollectionWindowRequest{Limit: 10},
		MerchantID: domain.EntityID(second.Merchant.ID),
	})
	require.NoError(t, err)
	assert.Equal(t, 1, byID.MerchantTotal)
	require.Len(t, byID.Merchants, 1)
	assert.Equal(t, domain.EntityID(second.Merchant.ID), byID.Merchants[0].Merchant.ID)

	disjoint, err := service.CatalogProjection(t.Context(), app.CatalogWindowRequest{
		Groups: app.CollectionWindowRequest{Limit: 1}, Categories: app.CollectionWindowRequest{Limit: 1},
		Merchants:     app.CollectionWindowRequest{Limit: 10},
		MerchantQuery: "roast",
		MerchantID:    domain.EntityID(second.Merchant.ID),
	})
	require.NoError(t, err)
	assert.Equal(t, 0, disjoint.MerchantTotal)
	assert.Empty(t, disjoint.Merchants)

	// Exercise the durable-profile CatalogProjection path, retired exclusion, collision-key match, and windowing.
	profile := newMemoryProfile(t, 5)
	profile.snapshot.Committed.Merchants[0].Label = "Straße Roasters"
	profile.snapshot.Committed.Merchants[0].CollisionKey = "strasse roasters"
	retiredID := profile.snapshot.Committed.Merchants[1].ID
	profile.snapshot.Committed.Merchants[1].Retired = true
	profile.snapshot.Committed.Transactions[1].MerchantID = profile.snapshot.Committed.Merchants[0].ID
	profileService, err := app.NewProfileService(t.Context(), profile)
	require.NoError(t, err)

	normalized, err := profileService.CatalogProjection(t.Context(), app.CatalogWindowRequest{
		ExpectedRevision: 5,
		Groups:           app.CollectionWindowRequest{Limit: 1},
		Categories:       app.CollectionWindowRequest{Limit: 1},
		Merchants:        app.CollectionWindowRequest{Offset: 0, Limit: 1},
		MerchantQuery:    "  STRASSE  ",
	})
	require.NoError(t, err)
	assert.Equal(t, 1, normalized.MerchantTotal)
	require.Len(t, normalized.Merchants, 1)
	assert.Equal(t, profile.snapshot.Committed.Merchants[0].ID, normalized.Merchants[0].Merchant.ID)

	retiredLookup, err := profileService.CatalogProjection(t.Context(), app.CatalogWindowRequest{
		ExpectedRevision: 5,
		Groups:           app.CollectionWindowRequest{Limit: 1},
		Categories:       app.CollectionWindowRequest{Limit: 1},
		Merchants:        app.CollectionWindowRequest{Limit: 10},
		MerchantID:       retiredID,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, retiredLookup.MerchantTotal)
	assert.Empty(t, retiredLookup.Merchants)
}

func TestMerchantProjectionByIDMatchesCatalogAndChecksRevision(t *testing.T) {
	t.Parallel()

	profile := newMemoryProfile(t, 5)
	primaryID := profile.snapshot.Committed.Merchants[0].ID
	retiredID := profile.snapshot.Committed.Merchants[1].ID
	firstAmount := profile.snapshot.Committed.Transactions[0].Amount
	secondAmount := domain.Money{Minor: -200, Currency: "EUR", Scale: 2}
	profile.snapshot.Committed.Transactions[1].MerchantID = primaryID
	profile.snapshot.Committed.Transactions[1].Amount = secondAmount
	profile.snapshot.Committed.Merchants[1].Retired = true
	service, err := app.NewProfileService(t.Context(), profile)
	require.NoError(t, err)

	merchant, found, err := service.MerchantProjectionByID(t.Context(), 5, primaryID)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, primaryID, merchant.Merchant.ID)
	assert.Equal(t, 2, merchant.TransactionCount)
	assert.Equal(t, []domain.Money{secondAmount, firstAmount}, merchant.Totals)

	_, found, err = service.MerchantProjectionByID(t.Context(), 5, retiredID)
	require.NoError(t, err)
	assert.False(t, found)

	_, found, err = service.MerchantProjectionByID(t.Context(), 5, "merchant_missing")
	require.NoError(t, err)
	assert.False(t, found)

	_, _, err = service.MerchantProjectionByID(t.Context(), 4, primaryID)
	require.Error(t, err)
	var appErr *app.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, app.AppRevisionConflict, appErr.Code)
}

func TestToolTransactionWindowUncategorizedMatchesSystemAndProviderCategories(t *testing.T) {
	t.Parallel()

	cases := []struct {
		id       string
		date     string
		catID    string
		catLabel string
		want     bool
	}{
		{id: "tx_system", date: "2026-01-10", catID: string(domain.UncategorizedCategoryID), catLabel: "Uncategorized", want: true},
		{id: "tx_plain_non_system", date: "2026-01-20", catID: "category_plain_uncat", catLabel: "Uncategorized", want: true},
		{id: "tx_provider_hex", date: "2026-02-15", catID: "category_provider_uncat", catLabel: "Uncategorized · 5b02", want: true},
		{id: "tx_provider_upper_space", date: "2026-02-16", catID: "category_provider_upper", catLabel: "  UNCATEGORIZED  · 5b02 ", want: true},
		{id: "tx_bad_suffix_words", date: "2026-02-17", catID: "category_bad_words", catLabel: "Uncategorized · Notes", want: false},
		{id: "tx_bad_suffix_odd", date: "2026-02-18", catID: "category_bad_odd", catLabel: "Uncategorized · 5b0", want: false},
		{id: "tx_similar", date: "2026-02-19", catID: "category_notes", catLabel: "Uncategorized Notes", want: false},
		{id: "tx_normal", date: "2026-02-20", catID: "category_food", catLabel: "Food", want: false},
	}
	txs := make([]domain.Transaction, 0, len(cases))
	var wantIDs []string
	for _, tc := range cases {
		tx := toolTransaction(t, tc.id, tc.date, "Merchant", tc.catLabel, "", -1000, "USD", 2)
		tx.Category.ID = tc.catID
		txs = append(txs, tx)
		if tc.want {
			wantIDs = append(wantIDs, tc.id)
		}
	}
	service, err := app.NewService(txs)
	require.NoError(t, err)

	allUncat, err := service.TransactionWindow(t.Context(), app.TransactionWindowRequest{
		Filter: app.TransactionFilter{UncategorizedOnly: true, IncludeHidden: true},
		Limit:  20,
	})
	require.NoError(t, err)
	assert.ElementsMatch(t, wantIDs, transactionIDsFromWindow(allUncat))

	febStart, err := domain.ParseDate("2026-02-01")
	require.NoError(t, err)
	febEnd, err := domain.ParseDate("2026-02-15")
	require.NoError(t, err)
	febOnly, err := service.TransactionWindow(t.Context(), app.TransactionWindowRequest{
		Filter: app.TransactionFilter{
			UncategorizedOnly: true,
			StartDate:         &febStart,
			EndDate:           &febEnd,
			IncludeHidden:     true,
		},
		Limit: 20,
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"tx_provider_hex"}, transactionIDsFromWindow(febOnly))

	for _, conflict := range []app.TransactionFilter{
		{UncategorizedOnly: true, CategoryID: domain.UncategorizedCategoryID},
		{UncategorizedOnly: true, CategoryLabel: "Food"},
	} {
		_, err = service.TransactionWindow(t.Context(), app.TransactionWindowRequest{
			Filter: conflict,
			Limit:  20,
		})
		require.Error(t, err)
		var appErr *app.AppError
		require.ErrorAs(t, err, &appErr)
		assert.Equal(t, app.AppInvalidOperation, appErr.Code)
	}
}

func toolTransaction(
	t *testing.T,
	id, date, merchant, category, notes string,
	minor int64,
	currency domain.Currency,
	scale uint8,
) domain.Transaction {
	t.Helper()
	parsed, err := domain.ParseDate(date)
	require.NoError(t, err)
	return domain.Transaction{
		ID: id, ProviderID: "provider_" + id, Provider: "fixture",
		Account: domain.EntityRef{ID: "account", Name: "Account"}, Date: parsed,
		Merchant: domain.EntityRef{ID: "merchant_" + id, Name: merchant},
		Category: domain.CategoryRef{ID: "category_" + id, Name: category, GroupID: "group", Group: "Group"},
		Amount:   domain.Money{Minor: minor, Currency: currency, Scale: scale}, Notes: notes,
	}
}

func transactionIDsFromWindow(window app.TransactionWindow) []string {
	result := make([]string, len(window.Rows))
	for index := range window.Rows {
		result[index] = window.Rows[index].ID
	}
	return result
}

func TestTransactionWindowReloadsExternalRevisionAndProjectsEffectiveState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	profile := newMemoryProfile(t, 5)
	service, err := app.NewProfileService(ctx, profile)
	require.NoError(t, err)

	profile.advanceExternally(hideOperation(1, "transaction_a"))
	projection, err := service.TransactionWindow(ctx, app.TransactionWindowRequest{
		Filter: app.TransactionFilter{IncludeHidden: true}, Limit: 100,
	})
	require.NoError(t, err)
	assert.Equal(t, uint64(6), projection.Revision)
	for _, transaction := range projection.Rows {
		if transaction.ID == "transaction_a" {
			assert.True(t, transaction.Hidden)
		}
	}

	_, err = service.Mutate(ctx, app.MutationRequest{
		Action: app.ActionEditCategory, ExpectedRevision: 6, State: detailViewState(),
		Selection: app.EmptySelection(),
		Target:    &app.RowTarget{Kind: app.IdentityTransaction, Identity: "transaction_b"},
		Input: app.EditInput{
			Scope: app.EditScopeTransactions, DestinationID: "category_a",
		},
	})
	require.NoError(t, err)
	projection, err = service.TransactionWindow(ctx, app.TransactionWindowRequest{
		Filter: app.TransactionFilter{CategoryID: "category_a", IncludeHidden: true}, Limit: 100,
	})
	require.NoError(t, err)
	assert.Equal(t, 2, projection.Total)
}
