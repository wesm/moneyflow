package mcp

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wesm/moneyflow/internal/app"
	"github.com/wesm/moneyflow/internal/domain"
)

func TestOfficialClientReadToolsUseExactMoneyAndLiteralNotesSearch(t *testing.T) {
	date, err := domain.ParseDate("2026-08-29")
	require.NoError(t, err)
	service, err := app.NewService([]domain.Transaction{{
		ID: "transaction_a", ProviderID: "provider_a", Provider: "fixture",
		Account: domain.EntityRef{ID: "account_a", Name: "Example Account"}, Date: date,
		Merchant: domain.EntityRef{ID: "merchant_a", Name: "Example Merchant"},
		Category: domain.CategoryRef{ID: "category_a", Name: "Food", GroupID: "group_a", Group: "Living"},
		Amount:   domain.Money{Minor: -9007199254740993, Currency: "USD", Scale: 2},
		Notes:    "literal [memo]",
	}, {
		ID: "transaction_hidden", ProviderID: "provider_hidden", Provider: "fixture",
		Account: domain.EntityRef{ID: "account_a", Name: "Example Account"}, Date: date,
		Merchant: domain.EntityRef{ID: "merchant_b", Name: "Hidden Merchant"},
		Category: domain.CategoryRef{ID: "category_a", Name: "Food", GroupID: "group_a", Group: "Living"},
		Amount:   domain.Money{Minor: -100, Currency: "USD", Scale: 2}, Hidden: true,
	}})
	require.NoError(t, err)
	client, cleanup := connectReadTestServer(t, service)
	defer cleanup()

	result, err := client.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "search_transactions", Arguments: map[string]any{"query": "[MEMO]", "limit": 10},
	})
	require.NoError(t, err)
	assert.False(t, result.IsError)
	structured, ok := result.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "1", structured["version"])
	rows := structured["transactions"].([]any)
	require.Len(t, rows, 1)
	amount := rows[0].(map[string]any)["money"].(map[string]any)
	assert.Equal(t, "-90071992547409.93", amount["amount"])
	assert.Equal(t, "-9007199254740993", amount["amount_minor"])
	text := result.Content[0].(*mcpsdk.TextContent).Text
	assert.JSONEq(t, text, mustJSON(t, structured))

	all, err := client.CallTool(t.Context(), &mcpsdk.CallToolParams{Name: "get_transactions"})
	require.NoError(t, err)
	assert.Equal(t, float64(2), all.StructuredContent.(map[string]any)["total"])
	visible, err := client.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "get_transactions", Arguments: map[string]any{"include_hidden": false},
	})
	require.NoError(t, err)
	assert.Equal(t, float64(1), visible.StructuredContent.(map[string]any)["total"])
	invalid, err := client.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "get_transactions", Arguments: map[string]any{"limit": 0},
	})
	require.NoError(t, err)
	assert.True(t, invalid.IsError)
	assert.Equal(t, "invalid_operation", invalid.StructuredContent.(map[string]any)["code"])
}

func TestOfficialClientResourcesMatchToolProjection(t *testing.T) {
	date, err := domain.ParseDate("2026-08-29")
	require.NoError(t, err)
	service, err := app.NewService([]domain.Transaction{{
		ID: "transaction_a", ProviderID: "provider_a", Provider: "fixture",
		Account: domain.EntityRef{ID: "account_a", Name: "Example Account"}, Date: date,
		Merchant: domain.EntityRef{ID: "merchant_a", Name: "Example Merchant"},
		Category: domain.CategoryRef{ID: "category_a", Name: "Food", GroupID: "group_a", Group: "Living"},
		Amount:   domain.Money{Minor: -1234, Currency: "USD", Scale: 2},
	}})
	require.NoError(t, err)
	client, cleanup := connectReadTestServer(t, service)
	defer cleanup()

	tests := []struct {
		uri       string
		tool      string
		arguments map[string]any
	}{
		{uri: resourceAccount, tool: "get_account_info", arguments: map[string]any{"partition_limit": 1000}},
		{uri: resourceCategories, tool: "get_categories", arguments: map[string]any{"group_limit": 1000, "category_limit": 1000}},
		{uri: resourceMerchantsTop, tool: "get_merchants", arguments: map[string]any{"limit": 50}},
		{uri: resourceMonthly, tool: "get_spending_summary", arguments: map[string]any{"start_date": "2026-08-01", "end_date": "2026-08-31", "group_by": "category", "limit": 1000}},
		{uri: resourceRecent, tool: "get_transactions", arguments: map[string]any{"include_hidden": true, "limit": 50}},
	}
	for _, test := range tests {
		t.Run(test.uri, func(t *testing.T) {
			tool, callErr := client.CallTool(t.Context(), &mcpsdk.CallToolParams{Name: test.tool, Arguments: test.arguments})
			require.NoError(t, callErr)
			assert.False(t, tool.IsError)
			resource, readErr := client.ReadResource(t.Context(), &mcpsdk.ReadResourceParams{URI: test.uri})
			require.NoError(t, readErr)
			require.Len(t, resource.Contents, 1)
			assert.JSONEq(t, tool.Content[0].(*mcpsdk.TextContent).Text, resource.Contents[0].Text)
		})
	}
}

func TestReadToolBoundsAccountPartitionsAndTransactionMatches(t *testing.T) {
	date, err := domain.ParseDate("2026-08-29")
	require.NoError(t, err)
	service, err := app.NewService([]domain.Transaction{
		{ID: "a", ProviderID: "provider-a", Provider: "fixture", Date: date, Account: domain.EntityRef{ID: "account", Name: "Account"}, Merchant: domain.EntityRef{ID: "merchant", Name: "Merchant"}, Category: domain.CategoryRef{ID: "category", Name: "Category", GroupID: "group", Group: "Group"}, Amount: domain.Money{Minor: -1, Currency: "EUR", Scale: 2}},
		{ID: "b", ProviderID: "provider-b", Provider: "fixture", Date: date, Account: domain.EntityRef{ID: "account", Name: "Account"}, Merchant: domain.EntityRef{ID: "merchant", Name: "Merchant"}, Category: domain.CategoryRef{ID: "category", Name: "Category", GroupID: "group", Group: "Group"}, Amount: domain.Money{Minor: -1, Currency: "USD", Scale: 2}},
	})
	require.NoError(t, err)
	client, cleanup := connectReadTestServer(t, service)
	defer cleanup()

	account, err := client.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "get_account_info", Arguments: map[string]any{"partition_offset": 1, "partition_limit": 1},
	})
	require.NoError(t, err)
	structured := account.StructuredContent.(map[string]any)
	window := structured["partition_window"].(map[string]any)
	assert.Equal(t, float64(2), window["total"])
	assert.Equal(t, float64(1), window["returned"])
	assert.Len(t, structured["money_partitions"].([]any), 1)

	for _, arguments := range []map[string]any{
		{"transaction_id": "a", "match_limit": 21},
		{"transaction_id": "a", "item_limit": 101},
	} {
		result, callErr := client.CallTool(t.Context(), &mcpsdk.CallToolParams{Name: "get_transaction_details", Arguments: arguments})
		require.NoError(t, callErr)
		assert.True(t, result.IsError)
		assert.Equal(t, "invalid_operation", result.StructuredContent.(map[string]any)["code"])
	}
}

func TestCalendarDefaultsUseInjectedClockLocation(t *testing.T) {
	location := time.FixedZone("UTC-minus-7", -7*60*60)
	clock := func() time.Time { return time.Date(2026, 8, 31, 23, 30, 0, 0, location) }
	start, end, err := spendingDates(clock, "", "")
	require.NoError(t, err)
	assert.Equal(t, "2026-08-02", start.String())
	assert.Equal(t, "2026-08-31", end.String())

	monthStart, monthEnd, err := currentMonth(clock())
	require.NoError(t, err)
	assert.Equal(t, "2026-08-01", monthStart.String())
	assert.Equal(t, "2026-08-31", monthEnd.String())
}

func TestGetMerchantsFiltersByQueryAndMerchantID(t *testing.T) {
	date, err := domain.ParseDate("2026-08-29")
	require.NoError(t, err)
	service, err := app.NewService([]domain.Transaction{
		{ID: "a", ProviderID: "provider-a", Provider: "fixture", Date: date, Account: domain.EntityRef{ID: "account", Name: "Account"}, Merchant: domain.EntityRef{ID: "merchant_alpha", Name: "North Roasters"}, Category: domain.CategoryRef{ID: "category", Name: "Food", GroupID: "group", Group: "Living"}, Amount: domain.Money{Minor: -500, Currency: "USD", Scale: 2}},
		{ID: "b", ProviderID: "provider-b", Provider: "fixture", Date: date, Account: domain.EntityRef{ID: "account", Name: "Account"}, Merchant: domain.EntityRef{ID: "merchant_beta", Name: "South Bakery"}, Category: domain.CategoryRef{ID: "category", Name: "Food", GroupID: "group", Group: "Living"}, Amount: domain.Money{Minor: -700, Currency: "USD", Scale: 2}},
	})
	require.NoError(t, err)
	client, cleanup := connectReadTestServer(t, service)
	defer cleanup()

	byQuery, err := client.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "get_merchants", Arguments: map[string]any{"query": "ROAST"},
	})
	require.NoError(t, err)
	require.False(t, byQuery.IsError)
	queryDoc := byQuery.StructuredContent.(map[string]any)
	assert.Equal(t, float64(1), queryDoc["window"].(map[string]any)["total"])
	assert.Equal(t, "merchant_alpha", queryDoc["merchants"].([]any)[0].(map[string]any)["id"])

	byID, err := client.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "get_merchants", Arguments: map[string]any{"merchant_id": "merchant_beta"},
	})
	require.NoError(t, err)
	require.False(t, byID.IsError)
	idDoc := byID.StructuredContent.(map[string]any)
	assert.Equal(t, float64(1), idDoc["window"].(map[string]any)["total"])
	assert.Equal(t, "South Bakery", idDoc["merchants"].([]any)[0].(map[string]any)["label"])

	noMatch, err := client.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "get_merchants", Arguments: map[string]any{"query": "nonexistent"},
	})
	require.NoError(t, err)
	require.False(t, noMatch.IsError)
	noMatchDoc := noMatch.StructuredContent.(map[string]any)
	assert.Equal(t, float64(0), noMatchDoc["window"].(map[string]any)["total"])
	merchantsList, ok := noMatchDoc["merchants"].([]any)
	require.True(t, ok, "empty merchants list must encode as [] instead of null")
	assert.Empty(t, merchantsList)
}

func TestTransactionDocumentsExposeAndSearchOriginalStatement(t *testing.T) {
	date, err := domain.ParseDate("2026-08-29")
	require.NoError(t, err)
	service, err := app.NewService([]domain.Transaction{
		{
			ID: "tx_raw", ProviderID: "provider-raw", Provider: "monarch", Date: date,
			Account:  domain.EntityRef{ID: "account", Name: "Account"},
			Merchant: domain.EntityRef{ID: "merchant_a", Name: "Friendly Merchant"},
			Category: domain.CategoryRef{ID: "category", Name: "Food", GroupID: "group", Group: "Living"},
			Amount:   domain.Money{Minor: -1250, Currency: "USD", Scale: 2},
			Metadata: map[string]string{domain.MetadataOriginalStatement: "POS DEBIT *CORNER STORE 9981"},
		},
		{
			ID: "tx_plain", ProviderID: "provider-plain", Provider: "monarch", Date: date,
			Account:  domain.EntityRef{ID: "account", Name: "Account"},
			Merchant: domain.EntityRef{ID: "merchant_b", Name: "Other Store"},
			Category: domain.CategoryRef{ID: "category", Name: "Food", GroupID: "group", Group: "Living"},
			Amount:   domain.Money{Minor: -500, Currency: "USD", Scale: 2},
		},
	})
	require.NoError(t, err)
	client, cleanup := connectReadTestServer(t, service)
	defer cleanup()

	searched, err := client.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "search_transactions", Arguments: map[string]any{"query": "corner store 9981"},
	})
	require.NoError(t, err)
	require.False(t, searched.IsError)
	searchDoc := searched.StructuredContent.(map[string]any)
	assert.Equal(t, float64(1), searchDoc["total"])
	row := searchDoc["transactions"].([]any)[0].(map[string]any)
	assert.Equal(t, "tx_raw", row["id"])
	assert.Equal(t, "POS DEBIT *CORNER STORE 9981", row["original_statement"])

	details, err := client.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "get_transaction_details", Arguments: map[string]any{"transaction_id": "tx_plain"},
	})
	require.NoError(t, err)
	require.False(t, details.IsError)
	txDoc := details.StructuredContent.(map[string]any)["transaction"].(map[string]any)
	_, hasStatement := txDoc["original_statement"]
	assert.False(t, hasStatement)
}

func TestGetUncategorizedTransactionsSupportsDateRangeAndProviderUncategorized(t *testing.T) {
	jan, err := domain.ParseDate("2026-01-12")
	require.NoError(t, err)
	feb, err := domain.ParseDate("2026-02-18")
	require.NoError(t, err)
	mar, err := domain.ParseDate("2026-03-05")
	require.NoError(t, err)
	service, err := app.NewService([]domain.Transaction{
		{
			ID: "tx_jan_hidden", ProviderID: "provider-jan", Provider: "fixture", Date: jan,
			Account:  domain.EntityRef{ID: "account", Name: "Account"},
			Merchant: domain.EntityRef{ID: "merchant_a", Name: "Alpha Cafe"},
			Category: domain.CategoryRef{ID: string(domain.UncategorizedCategoryID), Name: "Uncategorized", GroupID: string(domain.UncategorizedGroupID), Group: "Uncategorized"},
			Amount:   domain.Money{Minor: -500, Currency: "USD", Scale: 2},
			Hidden:   true,
		},
		{
			ID: "tx_feb", ProviderID: "provider-feb", Provider: "fixture", Date: feb,
			Account:  domain.EntityRef{ID: "account", Name: "Account"},
			Merchant: domain.EntityRef{ID: "merchant_b", Name: "Beta Market"},
			Category: domain.CategoryRef{ID: "category_provider_uncat", Name: "Uncategorized · 5b02", GroupID: "group_other", Group: "Other"},
			Amount:   domain.Money{Minor: -900, Currency: "USD", Scale: 2},
		},
		{
			ID: "tx_mar", ProviderID: "provider-mar", Provider: "fixture", Date: mar,
			Account:  domain.EntityRef{ID: "account", Name: "Account"},
			Merchant: domain.EntityRef{ID: "merchant_b", Name: "Beta Market"},
			Category: domain.CategoryRef{ID: "category_provider_uncat", Name: "Uncategorized · 5b02", GroupID: "group_other", Group: "Other"},
			Amount:   domain.Money{Minor: -1100, Currency: "USD", Scale: 2},
		},
		{
			ID: "tx_cat", ProviderID: "provider-cat", Provider: "fixture", Date: feb,
			Account:  domain.EntityRef{ID: "account", Name: "Account"},
			Merchant: domain.EntityRef{ID: "merchant_c", Name: "Beta Market"},
			Category: domain.CategoryRef{ID: "category_food", Name: "Food", GroupID: "group_living", Group: "Living"},
			Amount:   domain.Money{Minor: -1200, Currency: "USD", Scale: 2},
		},
	})
	require.NoError(t, err)
	client, cleanup := connectReadTestServer(t, service)
	defer cleanup()

	rowIDs := func(args map[string]any) []string {
		result, callErr := client.CallTool(t.Context(), &mcpsdk.CallToolParams{
			Name: "get_uncategorized_transactions", Arguments: args,
		})
		require.NoError(t, callErr)
		require.False(t, result.IsError, "%v", result.StructuredContent)
		rows := result.StructuredContent.(map[string]any)["transactions"].([]any)
		ids := make([]string, len(rows))
		for i, row := range rows {
			ids[i] = row.(map[string]any)["id"].(string)
		}
		return ids
	}

	// Includes hidden uncategorized rows and provider uncategorized categories.
	assert.Equal(t, []string{"tx_mar", "tx_feb", "tx_jan_hidden"}, rowIDs(map[string]any{}))
	// Start-only, end-only, same-day inclusive, and bounded + merchant filters.
	assert.Equal(t, []string{"tx_mar", "tx_feb"}, rowIDs(map[string]any{"start_date": "2026-02-01"}))
	assert.Equal(t, []string{"tx_feb", "tx_jan_hidden"}, rowIDs(map[string]any{"end_date": "2026-02-28"}))
	assert.Equal(t, []string{"tx_feb"}, rowIDs(map[string]any{"start_date": "2026-02-18", "end_date": "2026-02-18"}))
	assert.Equal(t, []string{"tx_feb"}, rowIDs(map[string]any{"start_date": "2026-02-01", "end_date": "2026-02-28", "merchant": "beta"}))

	for _, invalid := range []map[string]any{
		{"start_date": "not-a-date"},
		{"end_date": "not-a-date"},
		{"start_date": "2026-03-01", "end_date": "2026-02-01"},
	} {
		result, callErr := client.CallTool(t.Context(), &mcpsdk.CallToolParams{
			Name: "get_uncategorized_transactions", Arguments: invalid,
		})
		require.NoError(t, callErr)
		assert.True(t, result.IsError, "expected error for %v", invalid)
		assert.Equal(t, "invalid_operation", result.StructuredContent.(map[string]any)["code"])
	}
}

func TestTransactionDetailsReflectsPendingEdits(t *testing.T) {
	service, closeProfile := writeTestService(t, 2)
	defer closeProfile()
	client, stop := connectWriteTestServer(t, service, true)
	defer stop()

	accountRes, err := client.CallTool(t.Context(), &mcpsdk.CallToolParams{Name: "get_account_info"})
	require.NoError(t, err)
	require.False(t, accountRes.IsError)
	revision := accountRes.StructuredContent.(map[string]any)["revision"].(string)

	// Stage category, merchant (to Amazon to verify effective qualification too), and hidden edits on transaction_000.
	stagedCat := callWriteTool(t, client, "update_transaction_category", map[string]any{
		"expected_revision": revision, "transaction_id": "transaction_000", "category_id": "category_b",
	})
	require.False(t, stagedCat.IsError, "%v", stagedCat.StructuredContent)
	revision = stagedCat.StructuredContent.(map[string]any)["revision"].(string)

	stagedMerch := callWriteTool(t, client, "reassign_transactions_merchant", map[string]any{
		"expected_revision": revision, "transaction_ids": []string{"transaction_000"}, "new_merchant_label": "Amazon",
	})
	require.False(t, stagedMerch.IsError, "%v", stagedMerch.StructuredContent)
	revision = stagedMerch.StructuredContent.(map[string]any)["revision"].(string)

	stagedHide := callWriteTool(t, client, "toggle_transactions_hidden", map[string]any{
		"expected_revision": revision, "transaction_ids": []string{"transaction_000"},
	})
	require.False(t, stagedHide.IsError, "%v", stagedHide.StructuredContent)
	revision = stagedHide.StructuredContent.(map[string]any)["revision"].(string)

	for _, toolName := range []string{"get_transaction_details", "get_amazon_order_details"} {
		details, callErr := client.CallTool(t.Context(), &mcpsdk.CallToolParams{
			Name: toolName, Arguments: map[string]any{"transaction_id": "transaction_000"},
		})
		require.NoError(t, callErr)
		require.False(t, details.IsError, "%s: %v", toolName, details.StructuredContent)
		doc := details.StructuredContent.(map[string]any)
		tx := doc["transaction"].(map[string]any)
		assert.Equal(t, "category_b", tx["category"].(map[string]any)["id"], toolName)
		assert.Equal(t, "Category B", tx["category"].(map[string]any)["label"], toolName)
		assert.Equal(t, "Amazon", tx["merchant"].(map[string]any)["label"], toolName)
		assert.Equal(t, true, tx["hidden"], toolName)
		assert.Equal(t, true, doc["amazon_qualified"], toolName)
	}

	// Stage a deletion on transaction_001; effective lookup must report invalid_target until undone.
	stagedDel := callWriteTool(t, client, "delete_transactions", map[string]any{
		"expected_revision": revision, "transaction_ids": []string{"transaction_001"},
	})
	require.False(t, stagedDel.IsError, "%v", stagedDel.StructuredContent)
	revision = stagedDel.StructuredContent.(map[string]any)["revision"].(string)

	deletedDetails, err := client.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "get_transaction_details", Arguments: map[string]any{"transaction_id": "transaction_001"},
	})
	require.NoError(t, err)
	assert.True(t, deletedDetails.IsError)
	assert.Equal(t, "invalid_target", deletedDetails.StructuredContent.(map[string]any)["code"])

	undone := callWriteTool(t, client, "undo_changes", map[string]any{"expected_revision": revision})
	require.False(t, undone.IsError, "%v", undone.StructuredContent)

	restoredDetails, err := client.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "get_transaction_details", Arguments: map[string]any{"transaction_id": "transaction_001"},
	})
	require.NoError(t, err)
	require.False(t, restoredDetails.IsError, "%v", restoredDetails.StructuredContent)
	assert.Equal(t, "transaction_001", restoredDetails.StructuredContent.(map[string]any)["transaction"].(map[string]any)["id"])
}

func TestReviewDocumentsUseStableSnakeCaseWireTypes(t *testing.T) {
	date, err := domain.ParseDate("2026-08-29")
	require.NoError(t, err)
	document := ReviewDocument{
		Operations: reviewOperationDocuments([]app.ReviewOperation{{
			OperationID: "operation-a", Sequence: 99, Type: domain.OperationCategoryAssign,
			Active: true, AffectedCount: 2, Before: "Before", After: "After",
		}}),
		Targets: reviewTargetDocuments([]app.ReviewTarget{{
			TransactionID: "transaction-a", Date: date, Merchant: "Merchant", Category: "Category",
			Amount: domain.Money{Minor: -123456, Currency: "EUR", Scale: 2},
		}}),
	}
	encoded, err := json.Marshal(document)
	require.NoError(t, err)
	text := string(encoded)
	assert.Contains(t, text, `"operation_id":"operation-a"`)
	assert.Contains(t, text, `"affected_count":2`)
	assert.Contains(t, text, `"transaction_id":"transaction-a"`)
	assert.Contains(t, text,
		`"money":{"amount":"-1234.56","amount_minor":"-123456","currency":"EUR","scale":2}`)
	assert.NotContains(t, text, "OperationID")
	assert.NotContains(t, text, "Sequence")
}

func connectReadTestServer(t *testing.T, service *app.Service) (*mcpsdk.ClientSession, func()) {
	t.Helper()
	server, err := New(Dependencies{
		Service: service, ProfileID: "profile-a", ProfileName: "Profile A", ProfileRoot: t.TempDir(),
		Clock:  func() time.Time { return time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC) },
		Random: strings.NewReader(strings.Repeat("r", 128)), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}, Options{})
	require.NoError(t, err)
	clientTransport, serverTransport := mcpsdk.NewInMemoryTransports()
	serverSession, err := server.SDK.Connect(t.Context(), serverTransport, nil)
	require.NoError(t, err)
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "1"}, nil)
	clientSession, err := client.Connect(t.Context(), clientTransport, nil)
	require.NoError(t, err)
	cleanup := func() {
		require.NoError(t, clientSession.Close())
		require.NoError(t, serverSession.Close())
		require.NoError(t, server.Close(context.Background()))
	}
	return clientSession, cleanup
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	require.NoError(t, err)
	return string(encoded)
}
