package amazon

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wesm/moneyflow/internal/domain"
	"github.com/wesm/moneyflow/internal/importer/csvlimit"
)

var requiredHeaders = []string{
	"Order ID", "Order Date", "Product Name", "Order Status", "Shipment Status",
}

// Amazon has renamed these columns without changing what they hold. The older
// name comes first.
var (
	quantityHeaders = []string{"Quantity", "Original Quantity"}
	totalHeaders    = []string{"Total Owed", "Total Amount"}
)

// columns locates one file's fields and keeps the names it uses for renamed ones.
type columns struct {
	indexes  map[string]int
	quantity string
	total    string
}

// rowKind says what the importer does with one record.
type rowKind int

const (
	rowPurchase rowKind = iota
	rowCancelled
	rowOtherCurrency
)

// Parse validates and normalizes a complete bounded Amazon order-history candidate.
func Parse(
	ctx context.Context,
	files []SourceFile,
	settings Settings,
	limits Limits,
	observe ObserveFunc,
) (Candidate, error) {
	if err := limits.validate(); err != nil {
		return Candidate{}, err
	}
	if len(files) == 0 {
		return Candidate{}, newError(CodeEmpty, ErrEmpty)
	}
	if len(files) > limits.Files || settings.Scale > 9 || !domain.IsValidCurrency(settings.Currency) {
		return Candidate{}, newError(CodeInvalid, ErrInvalid)
	}
	files = append([]SourceFile(nil), files...)
	slices.SortFunc(files, func(left, right SourceFile) int {
		return strings.Compare(left.RelativeName, right.RelativeName)
	})
	candidate := Candidate{FileCount: len(files)}
	observed := make(map[string]struct{})
	observedSources := make(map[string]map[string][]orderObservation)
	var totalBytes int64
	for index, source := range files {
		if err := ctx.Err(); err != nil {
			return Candidate{}, err
		}
		if observe != nil {
			observe(Progress{Phase: "parsing", Completed: index, Total: len(files)})
		}
		if err := parseFile(
			ctx, source, settings, limits, &candidate, observed, observedSources, &totalBytes,
		); err != nil {
			return Candidate{}, err
		}
	}
	if err := deduplicateOverlappingOrders(&candidate, observedSources); err != nil {
		return Candidate{}, err
	}
	for orderID := range observed {
		candidate.ObservedOrderIDs = append(candidate.ObservedOrderIDs, orderID)
	}
	slices.Sort(candidate.ObservedOrderIDs)
	if len(candidate.Rows) == 0 && candidate.firstOtherCurrency != nil {
		return Candidate{}, candidate.firstOtherCurrency
	}
	if len(candidate.Rows) == 0 && len(candidate.ObservedOrderIDs) == 0 {
		return Candidate{}, newError(CodeEmpty, ErrEmpty)
	}
	digestFields := []string{"amazon-candidate-v1"}
	for _, orderID := range candidate.ObservedOrderIDs {
		digestFields = append(digestFields, "order", orderID)
	}
	for _, row := range candidate.Rows {
		digestFields = append(digestFields, "row", row.IdentityFingerprint, row.FullFingerprint)
	}
	candidate.Digest = canonicalDigest(digestFields)
	if observe != nil {
		observe(Progress{Phase: "parsing", Completed: len(files), Total: len(files)})
	}
	return candidate, nil
}

func parseFile(
	ctx context.Context,
	source SourceFile,
	settings Settings,
	limits Limits,
	candidate *Candidate,
	observed map[string]struct{},
	observedSources map[string]map[string][]orderObservation,
	totalBytes *int64,
) error {
	info, err := os.Lstat(source.Path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return newError(CodeInvalid, ErrInvalid)
	}
	if info.Size() > limits.BytesPerFile || *totalBytes > limits.TotalBytes-info.Size() {
		return newError(CodeTooLarge, ErrTooLarge)
	}
	*totalBytes += info.Size()
	file, err := os.Open(source.Path) // #nosec G304 -- coordinator/discovery supplies an inspected file.
	if err != nil {
		return newError(CodeInvalid, ErrInvalid)
	}
	defer func() { _ = file.Close() }()
	bounded := csvlimit.NewReader(&contextReader{ctx: ctx, reader: io.LimitReader(file, limits.BytesPerFile+1)}, limits.BytesPerRecord, limits.Columns)
	reader := csv.NewReader(bounded)
	reader.FieldsPerRecord = -1
	reader.ReuseRecord = false
	header, err := reader.Read()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if errors.Is(err, csvlimit.ErrLimit) {
			return newError(CodeTooLarge, ErrTooLarge)
		}
		return newError(CodeInvalid, ErrInvalid)
	}
	if len(header) > 0 {
		header[0] = strings.TrimPrefix(header[0], "\ufeff")
	}
	located, err := locateColumns(header, limits)
	if err != nil {
		return err
	}
	for record := 1; ; record++ {
		if err = ctx.Err(); err != nil {
			return err
		}
		fields, readErr := reader.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			if errors.Is(readErr, csvlimit.ErrLimit) {
				return newError(CodeTooLarge, ErrTooLarge)
			}
			return coordinateError(source.RelativeName, record, "", "invalid_csv", ErrInvalid)
		}
		candidate.LogicalRecordCount++
		if candidate.LogicalRecordCount > limits.Records {
			return newError(CodeTooLarge, ErrTooLarge)
		}
		if len(fields) > limits.Columns || recordBytes(fields) > limits.BytesPerRecord {
			return newError(CodeTooLarge, ErrTooLarge)
		}
		for _, field := range fields {
			if int64(len(field)) > limits.BytesPerField || !utf8.ValidString(field) {
				return coordinateError(source.RelativeName, record, "", "invalid_field", ErrInvalid)
			}
		}
		if blankRecord(fields) {
			candidate.BlankRecordCount++
			continue
		}
		row, kind, parseErr := parseRow(source.RelativeName, record, fields, located, settings)
		if parseErr != nil {
			return parseErr
		}
		if kind == rowOtherCurrency {
			if candidate.firstOtherCurrency == nil {
				candidate.firstOtherCurrency = coordinateError(
					source.RelativeName, record, "Currency", "currency_mismatch", ErrInvalid,
				)
			}
			candidate.OtherCurrencyRecordCount++
			continue
		}
		observed[row.OrderID] = struct{}{}
		if observedSources[row.OrderID] == nil {
			observedSources[row.OrderID] = make(map[string][]orderObservation)
		}
		fingerprint := row.FullFingerprint
		if kind == rowCancelled {
			fingerprint = "cancelled"
		}
		observedSources[row.OrderID][source.RelativeName] = append(
			observedSources[row.OrderID][source.RelativeName],
			orderObservation{fingerprint: fingerprint, record: record},
		)
		if kind == rowCancelled {
			candidate.CancelledRecordCount++
			continue
		}
		candidate.Rows = append(candidate.Rows, row)
	}
	return nil
}

func deduplicateOverlappingOrders(
	candidate *Candidate,
	observedSources map[string]map[string][]orderObservation,
) error {
	keepSource := make(map[string]string)
	for orderID, sourceSet := range observedSources {
		if len(sourceSet) < 2 {
			continue
		}
		sources := make([]string, 0, len(sourceSet))
		for source := range sourceSet {
			sources = append(sources, source)
		}
		slices.Sort(sources)
		reference := orderSourceFingerprints(sourceSet[sources[0]])
		for _, source := range sources[1:] {
			if !slices.Equal(reference, orderSourceFingerprints(sourceSet[source])) {
				return overlappingOrderError(source, sourceSet[source])
			}
		}
		keepSource[orderID] = sources[0]
	}
	if len(keepSource) == 0 {
		return nil
	}
	rows := candidate.Rows[:0]
	for _, row := range candidate.Rows {
		if source, duplicate := keepSource[row.OrderID]; duplicate && row.RelativeFilename != source {
			continue
		}
		rows = append(rows, row)
	}
	candidate.Rows = rows
	return nil
}

type orderObservation struct {
	fingerprint string
	record      int
}

func orderSourceFingerprints(observations []orderObservation) []string {
	fingerprints := make([]string, 0, len(observations))
	for _, observation := range observations {
		fingerprints = append(fingerprints, observation.fingerprint)
	}
	slices.Sort(fingerprints)
	return fingerprints
}

func overlappingOrderError(source string, observations []orderObservation) error {
	record := 1
	if len(observations) > 0 {
		record = observations[0].record
	}
	return coordinateError(source, record, "", "overlapping_order_conflict", ErrInvalid)
}

func locateColumns(headers []string, limits Limits) (columns, error) {
	if len(headers) == 0 || len(headers) > limits.Columns {
		return columns{}, newError(CodeInvalid, ErrInvalid)
	}
	indexes := make(map[string]int, len(headers))
	for index, header := range headers {
		if !utf8.ValidString(header) {
			return columns{}, newError(CodeInvalid, ErrInvalid)
		}
		if _, duplicate := indexes[header]; duplicate {
			return columns{}, newError(CodeInvalid, ErrInvalid)
		}
		indexes[header] = index
	}
	for _, required := range requiredHeaders {
		if _, ok := indexes[required]; !ok {
			return columns{}, newError(CodeInvalid, ErrInvalid)
		}
	}
	located := columns{indexes: indexes}
	for _, renamed := range []struct {
		column *string
		names  []string
	}{{&located.quantity, quantityHeaders}, {&located.total, totalHeaders}} {
		index := slices.IndexFunc(renamed.names, func(name string) bool {
			_, ok := indexes[name]
			return ok
		})
		if index < 0 {
			return columns{}, newError(CodeInvalid, ErrInvalid)
		}
		*renamed.column = renamed.names[index]
	}
	return located, nil
}

func parseRow(
	filename string,
	record int,
	fields []string,
	located columns,
	settings Settings,
) (Row, rowKind, error) {
	value := func(name string) string {
		index, ok := located.indexes[name]
		if !ok || index >= len(fields) {
			return ""
		}
		return fields[index]
	}
	orderID, err := domain.NormalizeDisplayLabel(value("Order ID"))
	if err != nil {
		return Row{}, 0, coordinateError(filename, record, "Order ID", "invalid_order_id", ErrInvalid)
	}
	status, err := domain.NormalizeDisplayLabel(value("Order Status"))
	if err != nil {
		return Row{}, 0, coordinateError(filename, record, "Order Status", "invalid_status", ErrInvalid)
	}
	if status == "Cancelled" {
		return Row{OrderID: orderID, OrderStatus: status}, rowCancelled, nil
	}
	currency := value("Currency")
	if currency == "" {
		currency = string(settings.Currency)
	}
	if !domain.IsValidCurrency(domain.Currency(currency)) {
		return Row{}, 0, coordinateError(filename, record, "Currency", "invalid_currency", ErrInvalid)
	}
	if currency != string(settings.Currency) {
		return Row{}, rowOtherCurrency, nil
	}
	date, err := parseOrderDate(value("Order Date"))
	if err != nil {
		return Row{}, 0, coordinateError(filename, record, "Order Date", "invalid_date", ErrInvalid)
	}
	product, err := domain.NormalizeDisplayLabel(strings.Map(withoutControl, value("Product Name")))
	if err != nil {
		return Row{}, 0, coordinateError(filename, record, "Product Name", "invalid_product", ErrInvalid)
	}
	amount, amountErr := parseAmazonMoney(value(located.total), settings.Currency, settings.Scale)
	if value(located.quantity) == "0" && amountErr == nil && amount.Minor == 0 {
		// Amazon never shipped or charged for this item, but left its order closed.
		return Row{OrderID: orderID, OrderStatus: status}, rowCancelled, nil
	}
	quantity, err := parseQuantity(value(located.quantity))
	if err != nil {
		return Row{}, 0, coordinateError(filename, record, located.quantity, "invalid_quantity", ErrInvalid)
	}
	if amountErr != nil || amount.Minor == math.MinInt64 {
		return Row{}, 0, coordinateError(filename, record, located.total, "invalid_money", ErrInvalid)
	}
	amount.Minor = -amount.Minor
	shipment, err := domain.NormalizeDisplayLabel(value("Shipment Status"))
	if err != nil {
		return Row{}, 0, coordinateError(filename, record, "Shipment Status", "invalid_status", ErrInvalid)
	}
	asin := strings.TrimSpace(value("ASIN"))
	asinless := ""
	if asin == "" || asin == "_ASINLESS_" {
		asin = ""
		asinless, err = ASINLessKey(product)
		if err != nil {
			return Row{}, 0, coordinateError(filename, record, "ASIN", "invalid_asin", ErrInvalid)
		}
	}
	var unitPrice *int64
	if raw := value("Unit Price"); raw != "" {
		unit, unitErr := parseAmazonMoney(raw, settings.Currency, settings.Scale)
		if unitErr != nil {
			return Row{}, 0, coordinateError(filename, record, "Unit Price", "invalid_money", ErrInvalid)
		}
		unitPrice = &unit.Minor
	}
	row := Row{
		OrderID: orderID, ProductName: product, ASIN: asin, ASINLessKey: asinless,
		OrderDate: date, Quantity: quantity, AmountMinor: amount.Minor,
		UnitPriceMinor: unitPrice, Currency: settings.Currency, Scale: settings.Scale,
		OrderStatus: status, ShipmentStatus: shipment,
		RelativeFilename: filename, Record: record,
	}
	fingerprints, err := Fingerprints(row)
	if err != nil {
		return Row{}, 0, coordinateError(filename, record, "", "invalid_identity", ErrInvalid)
	}
	row.IdentityFingerprint = fingerprints.Identity
	row.FullFingerprint = fingerprints.Full
	return row, rowPurchase, nil
}

// withoutControl turns tabs and line breaks into spaces and drops other control
// characters, for use with strings.Map.
func withoutControl(character rune) rune {
	switch {
	case !unicode.IsControl(character):
		return character
	case unicode.IsSpace(character):
		return ' '
	default:
		return -1
	}
}

func parseOrderDate(value string) (domain.Date, error) {
	if parsed, err := domain.ParseDate(value); err == nil {
		return parsed, nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return domain.Date{}, err
	}
	parsed = parsed.UTC()
	return domain.NewDate(parsed.Year(), parsed.Month(), parsed.Day())
}

func parseQuantity(value string) (int64, error) {
	if value == "" {
		return 1, nil
	}
	quantity, err := strconv.ParseInt(value, 10, 64)
	if err != nil || quantity < 1 {
		return 0, ErrInvalid
	}
	return quantity, nil
}

func parseAmazonMoney(value string, currency domain.Currency, scale uint8) (domain.Money, error) {
	if value == "" || strings.TrimSpace(value) != value {
		return domain.Money{}, ErrInvalid
	}
	sign := ""
	digits := value
	if strings.HasPrefix(digits, "+") || strings.HasPrefix(digits, "-") {
		sign, digits = digits[:1], digits[1:]
	}
	parts := strings.Split(digits, ".")
	if len(parts) > 2 || !validGroupedInteger(parts[0]) {
		return domain.Money{}, ErrInvalid
	}
	if len(parts) == 2 && strings.Contains(parts[1], ",") {
		return domain.Money{}, ErrInvalid
	}
	canonical := sign + strings.ReplaceAll(parts[0], ",", "")
	if len(parts) == 2 {
		canonical += "." + parts[1]
	}
	return domain.ParseMoney(domain.TrimExactZeroPrecision(canonical, scale), currency, scale)
}

func validGroupedInteger(value string) bool {
	if value == "" {
		return false
	}
	groups := strings.Split(value, ",")
	if len(groups) > 1 && (len(groups[0]) < 1 || len(groups[0]) > 3) {
		return false
	}
	for index, group := range groups {
		if index > 0 && len(group) != 3 {
			return false
		}
		for _, digit := range group {
			if digit < '0' || digit > '9' {
				return false
			}
		}
	}
	return true
}

func recordBytes(fields []string) int64 {
	var size int64
	for _, field := range fields {
		size += int64(len(field))
	}
	return size
}

func blankRecord(fields []string) bool {
	for _, field := range fields {
		if field != "" {
			return false
		}
	}
	return true
}

func (candidate Candidate) String() string {
	return fmt.Sprintf("Amazon candidate %s", candidate.Digest)
}
