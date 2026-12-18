package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ImportEntity is one provider-owned dimension identity before local ID mapping.
type ImportEntity struct {
	Kind       EntityKind
	ExternalID string
	Label      string
	// ParentExternalID is empty only when a category uses the protected Uncategorized group.
	ParentExternalID string
}

// ImportTransaction is one provider-owned transaction before local ID mapping.
type ImportTransaction struct {
	ExternalID         string
	AccountExternalID  string
	MerchantExternalID string
	// CategoryExternalID is empty only when the protected Uncategorized category applies.
	CategoryExternalID string
	// SystemCategoryID selects one installed protected category instead of a provider category.
	SystemCategoryID  EntityID
	Date              Date
	Amount            Money
	Notes             string
	OriginalStatement string
	Hidden            bool
	Pending           bool
}

// ImportTransactionSplit is one provider-owned split detail attached to a visible parent row.
type ImportTransactionSplit struct {
	ExternalID                    string
	ParentTransactionExternalID   string
	Position                      int
	SourceAmount                  int64
	SourceScale                   uint8
	Amount                        Money
	Memo                          string
	PayeeExternalID               string
	PayeeLabel                    string
	CategoryExternalID            string
	CategoryLabel                 string
	TransferAccountExternalID     string
	TransferTransactionExternalID string
}

// ImportWriteRestriction is a provider-owned mutation restriction before local ID mapping.
type ImportWriteRestriction struct {
	Kind       EntityKind
	ExternalID string
	Reason     string
}

// ImportSnapshot is one provider observation ready for identity mapping and persistence.
// Provider adapters may inspect pending rows while checking snapshot integrity, but omit them here.
// TransactionWindow is nil for complete history. Otherwise the snapshot holds only the
// transactions dated inside that inclusive range, and older local rows are outside its scope.
type ImportSnapshot struct {
	Accounts          []ImportEntity
	Merchants         []ImportEntity
	Groups            []ImportEntity
	Categories        []ImportEntity
	Transactions      []ImportTransaction
	Splits            []ImportTransactionSplit
	WriteRestrictions []ImportWriteRestriction
	TransactionWindow *DateRange
	ObservedAt        time.Time
}

// Clone returns a snapshot with independently owned slices.
func (snapshot ImportSnapshot) Clone() ImportSnapshot {
	snapshot.Accounts = append([]ImportEntity(nil), snapshot.Accounts...)
	snapshot.Merchants = append([]ImportEntity(nil), snapshot.Merchants...)
	snapshot.Groups = append([]ImportEntity(nil), snapshot.Groups...)
	snapshot.Categories = append([]ImportEntity(nil), snapshot.Categories...)
	snapshot.Transactions = append([]ImportTransaction(nil), snapshot.Transactions...)
	snapshot.Splits = append([]ImportTransactionSplit(nil), snapshot.Splits...)
	snapshot.WriteRestrictions = append([]ImportWriteRestriction(nil), snapshot.WriteRestrictions...)
	if snapshot.TransactionWindow != nil {
		window := *snapshot.TransactionWindow
		snapshot.TransactionWindow = &window
	}
	return snapshot
}

// InTransactionWindow reports whether a transaction date is within the snapshot's scope.
func (snapshot ImportSnapshot) InTransactionWindow(date Date) bool {
	window := snapshot.TransactionWindow
	return window == nil || (date.Compare(window.Start) >= 0 && date.Compare(window.End) <= 0)
}

// Validate checks provider-neutral identity, relationship, date, and exact-money invariants.
func (snapshot ImportSnapshot) Validate() error {
	if err := snapshot.validateScope(); err != nil {
		return err
	}
	accounts, err := validateImportEntities("account", EntityKindAccount, snapshot.Accounts, false)
	if err != nil {
		return err
	}
	merchants, err := validateImportEntities(
		"merchant", EntityKindMerchant, snapshot.Merchants, false,
	)
	if err != nil {
		return err
	}
	groups, err := validateImportEntities("group", EntityKindGroup, snapshot.Groups, false)
	if err != nil {
		return err
	}
	categories, err := validateImportEntities(
		"category", EntityKindCategory, snapshot.Categories, true,
	)
	if err != nil {
		return err
	}
	for index, category := range snapshot.Categories {
		if category.ParentExternalID == "" {
			continue
		}
		if _, ok := groups[category.ParentExternalID]; !ok {
			return fmt.Errorf(
				"validate import snapshot: category[%d] references unknown group",
				index,
			)
		}
	}

	transactions := make(map[string]struct{}, len(snapshot.Transactions))
	for index, transaction := range snapshot.Transactions {
		if err := validateImportTransaction(transaction); err != nil {
			return fmt.Errorf("validate import snapshot: transaction[%d]: %w", index, err)
		}
		if _, duplicate := transactions[transaction.ExternalID]; duplicate {
			return fmt.Errorf(
				"validate import snapshot: duplicate external identity for transaction %q",
				transaction.ExternalID,
			)
		}
		transactions[transaction.ExternalID] = struct{}{}
		if _, ok := accounts[transaction.AccountExternalID]; !ok {
			return fmt.Errorf("validate import snapshot: transaction[%d] references unknown account", index)
		}
		if _, ok := merchants[transaction.MerchantExternalID]; !ok {
			return fmt.Errorf("validate import snapshot: transaction[%d] references unknown merchant", index)
		}
		if transaction.CategoryExternalID != "" {
			if _, ok := categories[transaction.CategoryExternalID]; !ok {
				return fmt.Errorf("validate import snapshot: transaction[%d] references unknown category", index)
			}
		}
	}
	seenRestrictions := make(map[ImportWriteRestriction]struct{}, len(snapshot.WriteRestrictions))
	for _, restriction := range snapshot.WriteRestrictions {
		_, transactionExists := transactions[restriction.ExternalID]
		_, merchantExists := merchants[restriction.ExternalID]
		if restriction.Reason != "transfer" ||
			(restriction.Kind != EntityKindTransaction || !transactionExists) &&
				(restriction.Kind != EntityKindMerchant || !merchantExists) {
			return errors.New("validate import snapshot: invalid write restriction")
		}
		if _, duplicate := seenRestrictions[restriction]; duplicate {
			return errors.New("validate import snapshot: duplicate write restriction")
		}
		seenRestrictions[restriction] = struct{}{}
	}
	splits := make(map[string]struct{}, len(snapshot.Splits))
	positions := make(map[string]int)
	lastExternalID := make(map[string]string)
	for index, split := range snapshot.Splits {
		if split.ExternalID == "" || strings.TrimSpace(split.ExternalID) != split.ExternalID ||
			split.ParentTransactionExternalID == "" || split.Position < 0 || split.SourceScale != 3 ||
			!validCurrency(split.Amount.Currency) || split.Amount.Scale > 9 {
			return fmt.Errorf("validate import snapshot: split[%d] is invalid", index)
		}
		if _, ok := transactions[split.ParentTransactionExternalID]; !ok {
			return fmt.Errorf("validate import snapshot: split[%d] references unknown parent", index)
		}
		if _, duplicate := splits[split.ExternalID]; duplicate {
			return fmt.Errorf("validate import snapshot: duplicate split identity %q", split.ExternalID)
		}
		splits[split.ExternalID] = struct{}{}
		if split.Position != positions[split.ParentTransactionExternalID] {
			return fmt.Errorf("validate import snapshot: split[%d] position is not contiguous", index)
		}
		if split.Position > 0 && strings.Compare(
			split.ExternalID,
			lastExternalID[split.ParentTransactionExternalID],
		) <= 0 {
			return fmt.Errorf("validate import snapshot: split[%d] is not in stable order", index)
		}
		lastExternalID[split.ParentTransactionExternalID] = split.ExternalID
		positions[split.ParentTransactionExternalID]++
	}
	return nil
}

func validateImportEntities(
	name string,
	wantKind EntityKind,
	entities []ImportEntity,
	permitParent bool,
) (map[string]struct{}, error) {
	seen := make(map[string]struct{}, len(entities))
	for index, entity := range entities {
		if entity.Kind != wantKind {
			return nil, fmt.Errorf("validate import snapshot: %s[%d] has invalid kind", name, index)
		}
		if entity.ExternalID == "" || strings.TrimSpace(entity.ExternalID) != entity.ExternalID {
			return nil, fmt.Errorf("validate import snapshot: %s[%d] has invalid external ID", name, index)
		}
		normalizedLabel, labelErr := NormalizeDisplayLabel(entity.Label)
		if labelErr != nil || normalizedLabel != entity.Label {
			return nil, fmt.Errorf("validate import snapshot: %s[%d] has invalid label", name, index)
		}
		if !permitParent && entity.ParentExternalID != "" {
			return nil, fmt.Errorf("validate import snapshot: %s[%d] has unexpected parent", name, index)
		}
		if _, duplicate := seen[entity.ExternalID]; duplicate {
			return nil, fmt.Errorf(
				"validate import snapshot: duplicate external identity for %s %q",
				name,
				entity.ExternalID,
			)
		}
		seen[entity.ExternalID] = struct{}{}
	}
	return seen, nil
}

func validateImportTransaction(transaction ImportTransaction) error {
	for name, value := range map[string]string{
		"external ID": transaction.ExternalID,
		"account":     transaction.AccountExternalID,
		"merchant":    transaction.MerchantExternalID,
	} {
		if value == "" || strings.TrimSpace(value) != value {
			return fmt.Errorf("invalid %s", name)
		}
	}
	if transaction.CategoryExternalID != "" && transaction.SystemCategoryID != "" {
		return errors.New("category and system category are mutually exclusive")
	}
	if transaction.SystemCategoryID != "" && transaction.SystemCategoryID != SplitCategoryID {
		return errors.New("invalid system category")
	}
	if transaction.CategoryExternalID != "" &&
		strings.TrimSpace(transaction.CategoryExternalID) != transaction.CategoryExternalID {
		return errors.New("invalid category")
	}
	if _, err := NewDate(transaction.Date.Year(), transaction.Date.Month(), transaction.Date.Day()); err != nil {
		return fmt.Errorf("invalid date: %w", err)
	}
	if !validCurrency(transaction.Amount.Currency) || transaction.Amount.Scale > 9 {
		return errors.New("invalid money partition")
	}
	return nil
}

func (snapshot ImportSnapshot) validateScope() error {
	if snapshot.ObservedAt.IsZero() {
		return errors.New("validate import snapshot: observation time is zero")
	}
	window := snapshot.TransactionWindow
	if window == nil {
		return nil
	}
	if window.Start.IsZero() || window.End.IsZero() || window.Start.Compare(window.End) > 0 {
		return errors.New("validate import snapshot: transaction window is invalid")
	}
	for index, transaction := range snapshot.Transactions {
		if !snapshot.InTransactionWindow(transaction.Date) {
			return fmt.Errorf("validate import snapshot: transaction[%d] is outside the window", index)
		}
	}
	return nil
}
