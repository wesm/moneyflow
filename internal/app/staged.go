package app

import (
	"github.com/wesm/moneyflow/internal/analytics"
	"github.com/wesm/moneyflow/internal/domain"
)

// StagedValues lists the post-commit values of one transaction that differ from its
// committed row. Fields that do not change stay nil.
type StagedValues struct {
	Merchant *domain.EntityRef
	Category *domain.CategoryRef
	Hidden   *bool
	Deleted  bool
}

// decorateStagedValues fills Staged on window rows with pending edits. Rows stay committed.
func (service *Service) decorateStagedValues(rows []WebDetailRow) {
	service.mu.RLock()
	defer service.mu.RUnlock()
	pending := make(map[string]struct{})
	for index := range rows {
		id := rows[index].Row.Transaction.ID
		if _, isPending := service.localPending[id]; isPending {
			pending[id] = struct{}{}
		}
	}
	if len(pending) == 0 {
		return
	}
	effective := make(map[string]domain.Transaction, len(pending))
	for _, transaction := range service.transactions {
		if _, isPending := pending[transaction.ID]; isPending {
			effective[transaction.ID] = transaction
		}
	}
	for index := range rows {
		committed := rows[index].Row.Transaction
		if _, isPending := pending[committed.ID]; isPending {
			rows[index].Staged = stagedValues(committed, effective)
		}
	}
}

func stagedValues(
	committed domain.Transaction,
	effective map[string]domain.Transaction,
) *StagedValues {
	current, exists := effective[committed.ID]
	if !exists {
		return &StagedValues{Deleted: true}
	}
	var staged StagedValues
	changed := false
	if current.Merchant != committed.Merchant {
		merchant := current.Merchant
		staged.Merchant = &merchant
		changed = true
	}
	if current.Category != committed.Category {
		category := current.Category
		staged.Category = &category
		changed = true
	}
	if current.Hidden != committed.Hidden {
		hidden := current.Hidden
		staged.Hidden = &hidden
		changed = true
	}
	if !changed {
		return nil
	}
	return &staged
}

// decorateStagedAggregates gives a merchant or category row with pending edits the label its
// transactions take on commit, when every transaction of the row in the view takes the same
// new one. A row whose transactions keep, split, or delete their value keeps its committed label
// alone. An Amazon profile's search also matches product names, which this does not repeat, so
// its rows under a search show no staged label.
func (service *Service) decorateStagedAggregates(state AnalyticalState, rows []WebAggregateRow) {
	type rowKey struct {
		key      string
		currency domain.Currency
		scale    uint8
	}
	type outcome struct {
		label string
		mixed bool
	}
	outcomes := make(map[rowKey]*outcome)
	for _, row := range rows {
		editable := row.Row.Dimension == domain.DimensionMerchant ||
			row.Row.Dimension == domain.DimensionCategory
		if editable && row.Row.Flags.Pending {
			key := rowKey{row.Row.Key, row.Row.Total.Currency, row.Row.Total.Scale}
			outcomes[key] = &outcome{}
		}
	}
	if len(outcomes) == 0 {
		return
	}
	dimension := rows[0].Row.Dimension
	spec := analyticalQuerySpec(state)
	service.mu.RLock()
	defer service.mu.RUnlock()
	if service.amazonMatcher != nil && spec.Search != "" {
		return
	}
	members, err := analytics.Filter(service.browseTransactionsLocked(), spec)
	if err != nil {
		return
	}
	effective := make(map[string]domain.Transaction, len(service.localPending))
	for _, transaction := range service.transactions {
		if _, isPending := service.localPending[transaction.ID]; isPending {
			effective[transaction.ID] = transaction
		}
	}
	for _, committed := range members {
		key, _ := editedValue(committed, dimension)
		found := outcomes[rowKey{key, committed.Amount.Currency, committed.Amount.Scale}]
		if found == nil || found.mixed {
			continue
		}
		_, edited := service.localPending[committed.ID]
		current, remains := effective[committed.ID]
		// A transaction without an edit, or one a deletion removes, does not move with the row.
		if !edited || !remains {
			found.mixed = true
			continue
		}
		_, label := editedValue(current, dimension)
		if found.label != "" && found.label != label {
			found.mixed = true
			continue
		}
		found.label = label
	}
	for index := range rows {
		row := &rows[index]
		found := outcomes[rowKey{row.Row.Key, row.Row.Total.Currency, row.Row.Total.Scale}]
		if found != nil && !found.mixed && found.label != "" && found.label != row.Row.Label {
			label := found.label
			row.StagedLabel = &label
		}
	}
}

// editedValue returns a transaction's merchant or category ID and name.
func editedValue(transaction domain.Transaction, dimension domain.Dimension) (string, string) {
	if dimension == domain.DimensionMerchant {
		return transaction.Merchant.ID, transaction.Merchant.Name
	}
	return transaction.Category.ID, transaction.Category.Name
}
