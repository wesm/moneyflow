package amazon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wesm/moneyflow/internal/domain"
)

const requiredHeader = "Order ID,Order Date,Product Name,Quantity,Total Owed,Order Status,Shipment Status,ASIN,Currency,Unit Price\n"

// currentHeader has the columns Amazon uses in its "Order History.csv" export.
const currentHeader = "ASIN,Currency,Order Date,Order ID,Order Status,Original Quantity,Product Name,Shipment Status,Total Amount,Unit Price,Website\n"

func TestParseReadsTheCurrentAmazonExportLayout(t *testing.T) {
	t.Parallel()
	file := sourceCSV(t, "Your Amazon Orders/Order History.csv", "\ufeff"+currentHeader+
		`ASIN1,USD,2026-08-19T14:15:16.789Z,order-1,Closed,2,"Example, Product",Shipped,"1,240.50",617.25,Amazon.com`+"\n")

	candidate, err := Parse(context.Background(), []SourceFile{file}, Settings{
		Currency: "USD", Scale: 2,
	}, ProductionLimits, nil)
	require.NoError(t, err)
	require.Len(t, candidate.Rows, 1)
	row := candidate.Rows[0]
	assert.Equal(t, "order-1", row.OrderID)
	assert.Equal(t, "Example, Product", row.ProductName)
	assert.Equal(t, int64(2), row.Quantity)
	assert.Equal(t, int64(-124050), row.AmountMinor)
	assert.Equal(t, int64(61725), *row.UnitPriceMinor)
	assert.Equal(t, "2026-08-19", row.OrderDate.String())
}

func TestParseNamesTheColumnTheExportUses(t *testing.T) {
	t.Parallel()
	for column, row := range map[string]string{
		"Original Quantity": "ASIN1,USD,2026-08-19,order-1,Closed,some,Example Product,Shipped,12.34,12.34,Amazon.com\n",
		"Total Amount":      "ASIN1,USD,2026-08-19,order-1,Closed,1,Example Product,Shipped,not-money,12.34,Amazon.com\n",
	} {
		file := sourceCSV(t, "Order History.csv", currentHeader+row)
		_, err := Parse(context.Background(), []SourceFile{file}, Settings{
			Currency: "USD", Scale: 2,
		}, ProductionLimits, nil)
		var parseError *Error
		require.ErrorAs(t, err, &parseError, column)
		assert.Equal(t, column, parseError.Coordinate.Column)
	}
}

// Amazon keeps an item it never shipped or charged for as a closed row with
// quantity 0 and amount 0.
func TestParseTreatsAnItemWithNoQuantityOrChargeAsCancelled(t *testing.T) {
	t.Parallel()
	settings := Settings{Currency: "USD", Scale: 2}
	uncharged := sourceCSV(t, "Order History.csv", currentHeader+
		"ASIN1,USD,2026-08-19,order-1,Closed,1,Example Product,Shipped,12.34,12.34,Amazon.com\n"+
		"ASIN2,USD,2026-08-19,order-1,Closed,0,Example Unshipped Product,Not Available,0,5.00,Amazon.com\n")
	charged := sourceCSV(t, "Order History.csv", currentHeader+
		"ASIN2,USD,2026-08-19,order-1,Closed,0,Example Product,Not Available,5.00,5.00,Amazon.com\n")

	candidate, err := Parse(context.Background(), []SourceFile{uncharged}, settings, ProductionLimits, nil)
	_, chargedErr := Parse(context.Background(), []SourceFile{charged}, settings, ProductionLimits, nil)

	require.NoError(t, err)
	require.Len(t, candidate.Rows, 1)
	assert.Equal(t, "Example Product", candidate.Rows[0].ProductName)
	assert.Equal(t, 1, candidate.CancelledRecordCount)
	var parseError *Error
	require.ErrorAs(t, chargedErr, &parseError)
	assert.Equal(t, "invalid_quantity", parseError.Coordinate.Reason)
}

// Sellers write product names, and a few hold tabs or broken symbols.
func TestParseCleansControlCharactersFromProductNames(t *testing.T) {
	t.Parallel()
	file := sourceCSV(t, "Order History.csv", currentHeader+
		"ASIN1,USD,2026-08-19,order-1,Closed,1, \tExample\tBrand\u0099 Product,Shipped,12.34,12.34,Amazon.com\n")

	candidate, err := Parse(context.Background(), []SourceFile{file}, Settings{
		Currency: "USD", Scale: 2,
	}, ProductionLimits, nil)
	require.NoError(t, err)
	require.Len(t, candidate.Rows, 1)
	assert.Equal(t, "Example Brand Product", candidate.Rows[0].ProductName)
}

// One export holds every Amazon site the account has used.
func TestParseSkipsAndCountsOrdersInOtherCurrencies(t *testing.T) {
	t.Parallel()
	file := sourceCSV(t, "Order History.csv", currentHeader+
		"ASIN1,USD,2026-08-19,order-1,Closed,1,Example Product,Shipped,12.34,12.34,Amazon.com\n"+
		"ASIN2,JPY,2026-08-20,order-2,Closed,1,Example Foreign Product,Shipped,1000,1000,Amazon.co.jp\n")

	candidate, err := Parse(context.Background(), []SourceFile{file}, Settings{
		Currency: "USD", Scale: 2,
	}, ProductionLimits, nil)
	require.NoError(t, err)
	require.Len(t, candidate.Rows, 1)
	assert.Equal(t, "order-1", candidate.Rows[0].OrderID)
	assert.Equal(t, []string{"order-1"}, candidate.ObservedOrderIDs)
	assert.Equal(t, 1, candidate.OtherCurrencyRecordCount)
}

// The first import fixes a profile's currency, so a cancelled order must not let
// an export in another currency through.
func TestParseRejectsAnExportWithNoPurchasesInTheProfileCurrency(t *testing.T) {
	t.Parallel()
	file := sourceCSV(t, "Order History.csv", currentHeader+
		"ASIN1,EUR,2026-08-18,order-cancelled,Cancelled,0,Example Product,Not Available,0,12.34,Amazon.de\n"+
		"ASIN1,EUR,2026-08-19,order-1,Closed,1,Example Product,Shipped,12.34,12.34,Amazon.de\n")

	_, err := Parse(context.Background(), []SourceFile{file}, Settings{
		Currency: "USD", Scale: 2,
	}, ProductionLimits, nil)
	var parseError *Error
	require.ErrorAs(t, err, &parseError)
	assert.Equal(t, Coordinate{
		RelativeFilename: "Order History.csv", Record: 2, Column: "Currency", Reason: "currency_mismatch",
	}, parseError.Coordinate)
}

func TestParseNormalizesExactMoneyAndLogicalRecords(t *testing.T) {
	t.Parallel()
	file := sourceCSV(t, "Retail.OrderHistory.1.csv", "\ufeff"+requiredHeader+
		`order-1,2026-08-19T14:15:16Z,"Example, Product",2,"1,234.50",Closed,Delivered,ASIN1,USD,617.25`+"\r\n")

	candidate, err := Parse(context.Background(), []SourceFile{file}, Settings{
		Currency: "USD", Scale: 2,
	}, ProductionLimits, nil)
	require.NoError(t, err)
	require.Len(t, candidate.Rows, 1)
	row := candidate.Rows[0]
	assert.Equal(t, int64(-123450), row.AmountMinor)
	assert.Equal(t, int64(61725), *row.UnitPriceMinor)
	assert.Equal(t, int64(2), row.Quantity)
	assert.Equal(t, "2026-08-19", row.OrderDate.String())
	assert.Equal(t, 1, row.Record)
	assert.Equal(t, "Example, Product", row.ProductName)
	assert.Equal(t, []string{"order-1"}, candidate.ObservedOrderIDs)
}

// Amazon writes amounts with cents even in a currency without minor units,
// such as JPY.
func TestParseReadsWholeAmountsWrittenWithCents(t *testing.T) {
	t.Parallel()
	settings := Settings{Currency: "JPY", Scale: 0}
	file := sourceCSV(t, "Retail.OrderHistory.1.csv", requiredHeader+
		`order-1,2026-08-19T14:15:16Z,Example Product,2,"2,000.00",Closed,Delivered,ASIN1,JPY,1000.00`+"\n")
	fractional := sourceCSV(t, "Retail.OrderHistory.2.csv", requiredHeader+
		"order-2,2026-08-19,Example Product,1,1000.50,Closed,Delivered,ASIN2,JPY,1000.50\n")

	candidate, err := Parse(context.Background(), []SourceFile{file}, settings, ProductionLimits, nil)
	_, fractionalErr := Parse(context.Background(), []SourceFile{fractional}, settings, ProductionLimits, nil)

	require.NoError(t, err)
	require.Len(t, candidate.Rows, 1)
	assert.Equal(t, int64(-2000), candidate.Rows[0].AmountMinor)
	assert.Equal(t, int64(1000), *candidate.Rows[0].UnitPriceMinor)
	var parseError *Error
	require.ErrorAs(t, fractionalErr, &parseError)
	assert.Equal(t, "invalid_money", parseError.Coordinate.Reason)
}

func TestParseDefaultsBlankQuantityToOneAndMissingCurrencyToBinding(t *testing.T) {
	t.Parallel()
	header := "Order ID,Order Date,Product Name,Quantity,Total Owed,Order Status,Shipment Status\n"
	file := sourceCSV(t, "Retail.OrderHistory.old.csv", header+
		"order-2,2026-08-18,Example Product,,12.34,Closed,Delivered\n")

	candidate, err := Parse(context.Background(), []SourceFile{file}, Settings{
		Currency: "USD", Scale: 2,
	}, ProductionLimits, nil)
	require.NoError(t, err)
	require.Len(t, candidate.Rows, 1)
	assert.Equal(t, int64(1), candidate.Rows[0].Quantity)
	assert.Equal(t, domain.Currency("USD"), candidate.Rows[0].Currency)
	assert.NotEmpty(t, candidate.Rows[0].ASINLessKey)
}

func TestParseCancelledGarbageStillObservesOrder(t *testing.T) {
	t.Parallel()
	file := sourceCSV(t, "Retail.OrderHistory.cancelled.csv", requiredHeader+
		"order-cancelled,garbage,,,,Cancelled,,_ASINLESS_,EUR,garbage\n")

	candidate, err := Parse(context.Background(), []SourceFile{file}, Settings{
		Currency: "USD", Scale: 2,
	}, ProductionLimits, nil)
	require.NoError(t, err)
	assert.Empty(t, candidate.Rows)
	assert.Equal(t, []string{"order-cancelled"}, candidate.ObservedOrderIDs)
	assert.Equal(t, 1, candidate.CancelledRecordCount)
}

func TestParseInvalidActiveRowReturnsActionableCoordinate(t *testing.T) {
	t.Parallel()
	file := sourceCSV(t, "nested/Retail.OrderHistory.bad.csv", requiredHeader+
		"order-3,2026-08-18,Example Product,1,not-money,Closed,Delivered,ASIN3,USD,1.00\n")

	_, err := Parse(context.Background(), []SourceFile{file}, Settings{
		Currency: "USD", Scale: 2,
	}, ProductionLimits, nil)
	require.Error(t, err)
	var parseError *Error
	require.ErrorAs(t, err, &parseError)
	assert.Equal(t, CodeInvalid, parseError.Code)
	assert.Equal(t, Coordinate{
		RelativeFilename: "nested/Retail.OrderHistory.bad.csv",
		Record:           1, Column: "Total Owed", Reason: "invalid_money",
	}, parseError.Coordinate)
}

func TestParseSkipsFullyBlankLogicalRecord(t *testing.T) {
	t.Parallel()
	file := sourceCSV(t, "Retail.OrderHistory.blank.csv", requiredHeader+",,,,,,,,,\n"+
		"order-4,2026-08-18,Example Product,1,1.00,Closed,Delivered,ASIN4,USD,1.00\n")

	candidate, err := Parse(context.Background(), []SourceFile{file}, Settings{
		Currency: "USD", Scale: 2,
	}, ProductionLimits, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, candidate.BlankRecordCount)
	assert.Len(t, candidate.Rows, 1)
}

func TestParseRejectsInvalidCurrencyBindingBeforeReading(t *testing.T) {
	t.Parallel()
	file := sourceCSV(t, "Retail.OrderHistory.currency.csv", requiredHeader)

	for _, currency := range []domain.Currency{"usd", "US1", "€"} {
		_, err := Parse(context.Background(), []SourceFile{file}, Settings{
			Currency: currency, Scale: 2,
		}, ProductionLimits, nil)
		assert.Error(t, err, currency)
		var parseError *Error
		require.ErrorAs(t, err, &parseError)
		assert.Equal(t, CodeInvalid, parseError.Code)
	}
}

func TestParseEnforcesAggregateFileBudgetForDirectSources(t *testing.T) {
	t.Parallel()
	first := sourceCSV(t, "Retail.OrderHistory.1.csv", requiredHeader)
	second := sourceCSV(t, "Retail.OrderHistory.2.csv", requiredHeader)
	limits := ProductionLimits
	limits.TotalBytes = int64(len(requiredHeader)*2 - 1)

	_, err := Parse(context.Background(), []SourceFile{first, second}, Settings{
		Currency: "USD", Scale: 2,
	}, limits, nil)
	var parseError *Error
	require.ErrorAs(t, err, &parseError)
	assert.Equal(t, CodeTooLarge, parseError.Code)
}

func TestParseRejectsOversizedDataColumnCount(t *testing.T) {
	t.Parallel()
	file := sourceCSV(t, "Retail.OrderHistory.columns.csv", requiredHeader+
		"order-1,2026-08-19,Example Product,1,12.34,Closed,Delivered,ASIN1,USD,12.34,extra\n")
	limits := ProductionLimits
	limits.Columns = 10

	_, err := Parse(context.Background(), []SourceFile{file}, Settings{
		Currency: "USD", Scale: 2,
	}, limits, nil)
	var parseError *Error
	require.ErrorAs(t, err, &parseError)
	assert.Equal(t, CodeTooLarge, parseError.Code)
}

func TestParseReturnsContextCancellationFromCSVRead(t *testing.T) {
	t.Parallel()
	file := sourceCSV(t, "Retail.OrderHistory.cancel.csv", requiredHeader+
		"order-1,2026-08-19,Example Product,1,12.34,Closed,Delivered,ASIN1,USD,12.34\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := Parse(ctx, []SourceFile{file}, Settings{Currency: "USD", Scale: 2}, ProductionLimits, nil)
	assert.True(t, errors.Is(err, context.Canceled))
}

func TestParseDeduplicatesExactOrderObservationAcrossFiles(t *testing.T) {
	row := "order-overlap,2026-08-19,Example Product,1,12.34,Closed,Delivered,ASIN1,USD,12.34\n"
	first := sourceCSV(t, "Retail.OrderHistory.1.csv", requiredHeader+row)
	second := sourceCSV(t, "Retail.OrderHistory.2.csv", requiredHeader+row)

	candidate, err := Parse(context.Background(), []SourceFile{second, first}, Settings{
		Currency: "USD", Scale: 2,
	}, ProductionLimits, nil)
	require.NoError(t, err)
	require.Len(t, candidate.Rows, 1)
	assert.Equal(t, "Retail.OrderHistory.1.csv", candidate.Rows[0].RelativeFilename)
}

func TestParseRejectsConflictingOrderObservationAcrossFiles(t *testing.T) {
	first := sourceCSV(t, "Retail.OrderHistory.1.csv", requiredHeader+
		"order-overlap,2026-08-19,Example Product,1,12.34,Closed,Delivered,ASIN1,USD,12.34\n")
	second := sourceCSV(t, "Retail.OrderHistory.2.csv", requiredHeader+
		"order-overlap,2026-08-19,Example Product,1,13.34,Closed,Delivered,ASIN1,USD,13.34\n")

	_, err := Parse(context.Background(), []SourceFile{first, second}, Settings{
		Currency: "USD", Scale: 2,
	}, ProductionLimits, nil)
	var parseError *Error
	require.ErrorAs(t, err, &parseError)
	assert.Equal(t, Coordinate{
		RelativeFilename: "Retail.OrderHistory.2.csv", Record: 1,
		Reason: "overlapping_order_conflict",
	}, parseError.Coordinate)
}

func TestParseRejectsConflictingCancelledMultiplicityAcrossFiles(t *testing.T) {
	one := "order-overlap,garbage,garbage,,garbage,Cancelled,,_ASINLESS_,EUR,garbage\n"
	first := sourceCSV(t, "Retail.OrderHistory.1.csv", requiredHeader+one)
	second := sourceCSV(t, "Retail.OrderHistory.2.csv", requiredHeader+one+one)

	_, err := Parse(context.Background(), []SourceFile{first, second}, Settings{
		Currency: "USD", Scale: 2,
	}, ProductionLimits, nil)
	var parseError *Error
	require.ErrorAs(t, err, &parseError)
	assert.Equal(t, "overlapping_order_conflict", parseError.Coordinate.Reason)
	assert.Equal(t, "Retail.OrderHistory.2.csv", parseError.Coordinate.RelativeFilename)
}

func TestParseRejectsMixedActiveAndCancelledOverlapConflict(t *testing.T) {
	active := "order-overlap,2026-08-19,Example Product,1,12.34,Closed,Delivered,ASIN1,USD,12.34\n"
	cancelled := "order-overlap,garbage,garbage,,garbage,Cancelled,,_ASINLESS_,EUR,garbage\n"
	first := sourceCSV(t, "Retail.OrderHistory.1.csv", requiredHeader+active)
	second := sourceCSV(t, "Retail.OrderHistory.2.csv", requiredHeader+active+cancelled)

	_, err := Parse(context.Background(), []SourceFile{first, second}, Settings{
		Currency: "USD", Scale: 2,
	}, ProductionLimits, nil)
	var parseError *Error
	require.ErrorAs(t, err, &parseError)
	assert.Equal(t, "overlapping_order_conflict", parseError.Coordinate.Reason)
}

func sourceCSV(t *testing.T, relativeName string, contents string) SourceFile {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, filepath.Base(relativeName))
	require.NoError(t, os.WriteFile(path, []byte(contents), 0o600))
	return SourceFile{RelativeName: relativeName, Path: path}
}
